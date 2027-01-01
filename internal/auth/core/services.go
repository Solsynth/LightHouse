// Package core holds the shared service graph handed to modules. It is built
// once by package app and never imports the module registry, which keeps the
// dependency direction one-way: app -> core + module, modules -> core + module.
package core

import (
	"log/slog"

	"gorm.io/gorm"

	"src.solsynth.dev/sosys/auth/actionlog"
	"src.solsynth.dev/sosys/auth/auth"
	"src.solsynth.dev/sosys/auth/broadcast"
	"src.solsynth.dev/sosys/auth/config"
	"src.solsynth.dev/sosys/auth/geo"
	"src.solsynth.dev/sosys/auth/grpcclient"
	"src.solsynth.dev/sosys/auth/middleware"
	"src.solsynth.dev/sosys/auth/nats"
	"src.solsynth.dev/sosys/auth/oauthconnections"
	"src.solsynth.dev/sosys/auth/permission"
	"src.solsynth.dev/sosys/auth/presence"
	"src.solsynth.dev/sosys/auth/redis"
	"src.solsynth.dev/sosys/auth/relationship"
	"src.solsynth.dev/sosys/auth/spell"
	"src.solsynth.dev/sosys/auth/store"
)

// Services is the shared, already-constructed core graph. Modules must treat
// nil optional services as unavailable rather than assuming they exist.
type Services struct {
	Config     *config.Config
	DB         *gorm.DB
	Store      *store.Store
	Redis      *redis.Client
	NATS       *nats.Client
	JWT        *auth.JWTService
	Auth       *auth.AuthService
	Token      *auth.TokenAuthService
	SingleUser *auth.SingleUser
	Perm       *permission.Service
	Logs       *actionlog.Service
	Spells     *spell.Service
	Geo        *geo.Service
	Presence   *auth.DevicePresence
	Toucher    *middleware.LastSeenToucher
	Clients    *grpcclient.Clients
	Log        *slog.Logger
	// PresenceResolver assembles the computed half of an account status
	// (live devices, idle state, viewer visibility) for the status RPCs and
	// the websocket broadcasts. Redis and Blade are optional.
	PresenceResolver *presence.Resolver
	// Broadcast fans status and presence-activity changes out to friends on
	// Blade's websocket push subject.
	Broadcast *broadcast.Broadcaster

	// ConnectionTokens refreshes expiring provider credentials before a
	// trusted service reads them. It is nil only in tests that do not touch
	// account connections.
	ConnectionTokens *oauthconnections.Service

	// Relationships is the social-graph read service. It is nil unless the
	// relationships module is enabled, so gRPC relationship RPCs report
	// Unimplemented instead of answering from a table that may not exist.
	Relationships *relationship.Service
}
