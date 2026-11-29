package core

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/config"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/metadata"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/model"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// Services holds the Pulsar core dependency graph.
type Services struct {
	*app.Env
	Config *config.Config
	Store  *store.Store
	// RenderMediaShare is an optional hook installed by webui to render
	// media share pages (/m/:id, /share/m/:id) inside the SSR mainframe
	// template with Vue islands.
	RenderMediaShare func(c *gin.Context, m *metadata.UnifiedMedia)
}

// PublishSessionUpdate pushes live playback session changes to WebSocket
// clients via Blade. The actor receives the update for its own UI; friends
// need it too because their presence strips and toasts are invalidated by the
// same packet.
func (s *Services) PublishSessionUpdate(ctx context.Context, accountID uuid.UUID, session *model.ActiveSession) {
	if s.NATS == nil || !s.NATS.Enabled() {
		return
	}
	payload := map[string]any{
		"account_id": accountID.String(),
		"session":    session,
	}
	if err := s.NATS.PublishWS(ctx, accountID.String(), "account.presence.activities.updated", payload); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to push session update via websocket", "account_id", accountID, "error", err)
		}
	}
	s.publishSessionToFriends(ctx, accountID, payload)
}

// publishSessionToFriends resolves the social graph in Stargate and fans the
// same packet out to each friend. Missing relationship RPCs only disable the
// realtime fan-out; the account's own push above still lands.
func (s *Services) publishSessionToFriends(ctx context.Context, accountID uuid.UUID, payload map[string]any) {
	if s.Clients == nil || s.Clients.Profile == nil {
		return
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	resp, err := s.Clients.Profile.ListFriends(callCtx, &gen.DyListRelationshipSimpleRequest{
		RelationIdentifier: &gen.DyListRelationshipSimpleRequest_AccountId{
			AccountId: accountID.String(),
		},
	})
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to resolve friends for presence push", "account_id", accountID, "error", err)
		}
		return
	}
	if len(resp.GetAccountsId()) == 0 {
		return
	}
	if err := s.NATS.PublishWSToAccounts(
		callCtx,
		resp.GetAccountsId(),
		"account.presence.activities.updated",
		payload,
		"",
	); err != nil && s.Log != nil {
		s.Log.Warn("failed to push session update to friends", "account_id", accountID, "error", err)
	}
}

// PublishScrobbleCreated pushes one timeline event onto the fleet's
// timeline_events stream when a scrobble is written. The persisted account and
// feed timelines skip playback rows and read scrobble history from Pulsar
// directly; this event remains for realtime consumers. A disabled or absent
// NATS connection is a no-op.
func (s *Services) PublishScrobbleCreated(ctx context.Context, accountID uuid.UUID, scrobble *model.Scrobble) {
	if s.NATS == nil || !s.NATS.Enabled() {
		return
	}
	if err := s.NATS.Bus.PublishTimeline(ctx, "pulsar", "scrobble.created", accountID.String(), scrobble.PlayedAt, scrobble); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to publish scrobble event", "scrobble_id", scrobble.ID, "error", err)
		}
	}
}

// reviewEventTypes maps a review mutation to its timeline event type; the
// delete action folds in as its own event so the timeline records the removal
// instead of silently keeping a review that no longer exists.
var reviewEventTypes = map[string]string{
	"created": "work.reviewed",
	"updated": "work.reviewed",
	"deleted": "work.review_deleted",
}

// PublishReviewUpdated pushes a review create, update or delete onto the
// fleet's timeline_events stream so Stargate's account timeline can fold it
// in. A disabled or absent NATS connection is a no-op.
func (s *Services) PublishReviewUpdated(ctx context.Context, action string, review *model.Review) {
	if s.NATS == nil || !s.NATS.Enabled() {
		return
	}
	eventType, ok := reviewEventTypes[action]
	if !ok {
		return
	}
	if err := s.NATS.Bus.PublishTimeline(ctx, "pulsar", eventType, review.AccountID.String(), review.UpdatedAt, review); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to publish review event", "review_id", review.ID, "error", err)
		}
	}
}

// WorkStatusEvent is the timeline payload of one collection item status
// change (`plan_to_watch` → `watching`, …).
type WorkStatusEvent struct {
	CollectionID string  `json:"collection_id"`
	ItemID       string  `json:"item_id"`
	CatalogID    *string `json:"catalog_id,omitempty"`
	Status       string  `json:"status"`
}

// PublishWorkStatusUpdated emits the timeline event for a work status change
// so Stargate's account timeline and Sphere's explorable feed can fold it in.
// A disabled or absent NATS connection is a no-op.
func (s *Services) PublishWorkStatusUpdated(ctx context.Context, accountID uuid.UUID, item *model.CollectionItem) {
	if s.NATS == nil || !s.NATS.Enabled() || item == nil || item.Status == nil {
		return
	}
	event := WorkStatusEvent{
		CollectionID: item.CollectionID.String(),
		ItemID:       item.ID.String(),
		Status:       *item.Status,
	}
	if item.CatalogID != nil {
		catalogID := item.CatalogID.String()
		event.CatalogID = &catalogID
	}
	if err := s.NATS.Bus.PublishTimeline(ctx, "pulsar", "work.status_updated", accountID.String(), time.Now().UTC(), event); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to publish work status event", "item_id", item.ID, "error", err)
		}
	}
}

// ResolveAccount resolves an identifier (UUID or username) to an account UUID.
func (s *Services) ResolveAccount(ctx context.Context, identifier string) (uuid.UUID, error) {
	identifier = strings.TrimSpace(identifier)
	if id, err := uuid.Parse(identifier); err == nil {
		return id, nil
	}

	// Try lookup via Stargate Account gRPC service
	if s.Clients != nil && s.Clients.Account != nil {
		resp, err := s.Clients.Account.SearchAccount(ctx, &gen.DySearchAccountRequest{Query: identifier})
		if err == nil && resp != nil {
			for _, acc := range resp.GetAccounts() {
				if strings.EqualFold(acc.GetName(), identifier) || strings.EqualFold(acc.GetNick(), identifier) {
					if accID, err := uuid.Parse(acc.GetId()); err == nil {
						return accID, nil
					}
				}
			}
		}
	}

	return uuid.Nil, gormErrNotFound
}

type errNotFound string

func (e errNotFound) Error() string { return string(e) }

const gormErrNotFound = errNotFound("account not found")
