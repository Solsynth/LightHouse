// Package app owns the Sphere process bootstrap. It builds the shared core
// graph, applies the core schema prerequisites and runs the HTTP and gRPC
// servers through the shared Lighthouse bootstrap.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/confighub"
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
			resolveHubConfig(ctx, cfg, log)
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

// hubCandidates lists every Blade config-hub entry sphere may need, mapped to
// the config field it fills. Only empty fields get filled; a deployment that
// pins its values in config never talks to the hub.
func hubCandidates(cfg *config.Config) map[string]*string {
	candidates := map[string]*string{}
	if cfg.MediaProxy.Enabled {
		candidates[confighub.NameMediaProxySigningKey] = &cfg.MediaProxy.SigningKey
		candidates[confighub.NameMediaProxyCatalogURL] = &cfg.MediaProxy.CatalogURL
	}
	// The worker needs both halves; an empty target with a filled secret (or
	// the reverse) would still leave it disabled, so fill both when either
	// is missing.
	if cfg.EdgeWorker.Target == "" || cfg.EdgeWorker.Secret == "" {
		candidates[confighub.NameEdgeWorkerTarget] = &cfg.EdgeWorker.Target
		candidates[confighub.NameEdgeWorkerSecret] = &cfg.EdgeWorker.Secret
	}
	for name, target := range candidates {
		if strings.TrimSpace(*target) != "" {
			delete(candidates, name)
		}
	}
	return candidates
}

// resolveHubConfig fills unset settings from Blade's config hub. Any hub
// failure is a warning: static config keeps working with Blade unreachable.
func resolveHubConfig(ctx context.Context, cfg *config.Config, log *slog.Logger) {
	names := hubCandidates(cfg)
	if len(names) == 0 {
		return
	}
	client, err := confighub.New(&cfg.Base, cfg.GRPCFiles())
	if err != nil {
		log.Warn("config hub unavailable; keeping static configuration", "error", err)
		return
	}
	defer client.Close()
	resolved, err := client.Resolve(ctx, slices.Collect(maps.Keys(names))...)
	if err != nil {
		log.Warn("config hub resolve failed; keeping static configuration", "error", err)
		return
	}
	confighub.FillIfEmpty(names, resolved, log)
}
