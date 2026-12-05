// Package app owns the Sphere process bootstrap. It builds the shared core
// graph, applies the core schema prerequisites and runs the HTTP and gRPC
// servers through the shared Lighthouse bootstrap.
package app

import (
	"context"
	"fmt"
	"log/slog"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/mediaproxy"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/migrate"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/modules/standard"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

// Run boots the Sphere service.
func Run(parent context.Context, log *slog.Logger) error {
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	return RunWith(parent, log, cfg, standard.Modules())
}

// RunWith boots Sphere with an explicit configuration and module set. Tests and
// private builds use it to swap the compiled-in modules.
func RunWith(parent context.Context, log *slog.Logger, cfg *config.Config, factories []module.Factory[core.Services]) error {
	if cfg == nil {
		return fmt.Errorf("sphere: configuration is required")
	}
	return platformapp.Run(parent, log, platformapp.Options[core.Services]{
		Name:      "sphere",
		Base:      &cfg.Base,
		Factories: factories,
		Migrate:   migrate.Run,
		Build: func(ctx context.Context, env *platformapp.Env) (*core.Services, error) {
			proxy, err := mediaproxy.New(cfg.MediaProxy, log)
			if err != nil {
				return nil, fmt.Errorf("sphere: media proxy: %w", err)
			}
			proxy.Start(ctx)
			// Store conversions rewrite external file references through this
			// hook; a disabled or relay-less proxy leaves it a no-op.
			store.MediaURL = proxy.URL
			return &core.Services{Env: env, Config: cfg, MediaProxy: proxy}, nil
		},
	})
}

// LogLevel is exported for cmd/sphere.
func LogLevel() slog.Level { return platformapp.LogLevel() }
