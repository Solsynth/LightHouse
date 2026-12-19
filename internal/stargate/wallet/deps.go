package wallet

import (
	"context"
	"log/slog"

	"src.solsynth.dev/sosys/stargate/config"
	"src.solsynth.dev/sosys/stargate/grpcclient"
	"src.solsynth.dev/sosys/stargate/middleware"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/ports"
)

// ActionLogSink records account action logs. It matches
// actionlog.Service.Create, so modules hand their core sink straight in; the
// C# wallet called it RemoteActionLogService (a fire-and-forget gRPC client to
// Stargate), so the same failure semantics apply here: emit and ignore.
type ActionLogSink interface {
	Create(ctx context.Context, accountID string, action model.ActionLogType, meta map[string]any, userAgent, ipAddress string, location *string, sessionID *string) error
}

// AuthorizedAppScopes resolves the durable scopes a user granted an app. The
// store implements it; Basic invoice auth uses it so background billing works
// after access tokens expire and stops as soon as the user revokes the app.
type AuthorizedAppScopes interface {
	GetAuthorizedAppScopes(ctx context.Context, accountID, appID string) ([]string, error)
}

// Deps is everything the wallet HTTP, gRPC and job surfaces share.
type Deps struct {
	Service        *Service
	Perm           middleware.PermissionChecker
	AuthorizedApps AuthorizedAppScopes
	Log            *slog.Logger
	Ports          *ports.Set
	Clients        *grpcclient.Clients
	Config         *config.Config
	Settings       map[string]any
}
