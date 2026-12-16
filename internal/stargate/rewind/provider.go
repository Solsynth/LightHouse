// Package rewind implements Stargate's half of the yearly Rewind
// aggregation: a DyRewindService provider that answers with the account's
// check-in and activity rhythm for one year. Stitching the fleet's answers
// into one entry is Pulsar's job (internal/pulsar/modules/rewind); Stargate
// no longer aggregates or stores rewind documents.
package rewind

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"

	"github.com/google/uuid"
	"gorm.io/gorm"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/stargate/model"
)

// ServiceID is the key Pulsar files this document under.
const ServiceID = "stargate"

// AccountLookup hydrates the profile timezone the rhythm uses.
type AccountLookup interface {
	GetAccountWithProfile(ctx context.Context, id uuid.UUID) (*model.Account, error)
}

// Server answers DyRewindService for Stargate's own data.
type Server struct {
	gen.UnimplementedDyRewindServiceServer
	DB       *gorm.DB
	Accounts AccountLookup
	Log      *slog.Logger

	missingCheckInTableOnce sync.Once
}

// GetRewindEvent builds the account's Stargate highlights for one year.
func (s *Server) GetRewindEvent(ctx context.Context, req *gen.DyRequestRewindEvent) (*gen.DyRewindEvent, error) {
	accountIDStr := strings.TrimSpace(req.GetAccountId())
	if accountIDStr == "" {
		return &gen.DyRewindEvent{ServiceId: ServiceID}, nil
	}
	accountID, err := uuid.Parse(accountIDStr)
	if err != nil {
		return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: ServiceID}, nil
	}

	account := s.lookupAccount(ctx, accountID)
	stats, err := s.stats(ctx, account, accountID, int(req.GetYear()))
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(stats)
	if err != nil {
		return nil, err
	}
	return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: ServiceID, Data: raw}, nil
}

func (s *Server) lookupAccount(ctx context.Context, accountID uuid.UUID) *model.Account {
	if s.Accounts == nil {
		return nil
	}
	account, err := s.Accounts.GetAccountWithProfile(ctx, accountID)
	if err != nil {
		s.log().Warn("rewind account hydration failed", "account_id", accountID.String(), "error", err)
		return nil
	}
	return account
}

func (s *Server) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}
