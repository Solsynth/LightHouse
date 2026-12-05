// Package app owns the Pulsar process bootstrap. It builds the shared core
// graph, applies core schema prerequisites, and runs the HTTP and gRPC
// servers through the shared Lighthouse bootstrap.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/mediaproxy"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/config"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/core"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/migrate"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/model"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/modules/standard"
	"src.solsynth.dev/sosys/lighthouse/internal/pulsar/store"
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

// Run boots the Pulsar service.
func Run(parent context.Context, log *slog.Logger) error {
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	return RunWith(parent, log, cfg, standard.Modules())
}

// RunWith boots Pulsar with an explicit configuration and module set.
func RunWith(parent context.Context, log *slog.Logger, cfg *config.Config, factories []module.Factory[core.Services]) error {
	if cfg == nil {
		return fmt.Errorf("pulsar: configuration is required")
	}
	return platformapp.Run(parent, log, platformapp.Options[core.Services]{
		Name:      "pulsar",
		Base:      &cfg.Base,
		Factories: factories,
		Migrate:   migrate.Run,
		Build: func(ctx context.Context, env *platformapp.Env) (*core.Services, error) {
			st := store.New(env.DB)
			proxy, err := mediaproxy.New(cfg.MediaProxy, log)
			if err != nil {
				return nil, fmt.Errorf("pulsar: media proxy: %w", err)
			}
			proxy.Start(ctx)
			// Model hooks and response helpers read this at call time, so an
			// uninstalled proxy leaves them a no-op.
			model.Proxy = proxy
			return &core.Services{
				Env:        env,
				Config:     cfg,
				Store:      st,
				MediaProxy: proxy,
			}, nil
		},
		RegisterCore: func(_ context.Context, host *module.Host[core.Services]) error {
			registerWebRedirects(host.Engine, cfg.SiteUrl)
			return nil
		},
	})
}

// registerWebRedirects keeps legacy mu.solian.app web routes alive by
// redirecting browsers to FloatLand.
func registerWebRedirects(engine *gin.Engine, siteURL string) {
	if engine == nil {
		return
	}
	base := strings.TrimRight(strings.TrimSpace(siteURL), "/")
	if base == "" {
		base = "https://solian.app"
	}

	redirectHome := func(c *gin.Context) {
		c.Redirect(http.StatusFound, base+"/")
	}
	redirectProfile := func(c *gin.Context) {
		id := strings.TrimSpace(c.Param("identifier"))
		if id == "" {
			c.Redirect(http.StatusFound, base+"/")
			return
		}
		c.Redirect(http.StatusFound, base+"/accounts/"+url.PathEscape(id)+"?tab=media")
	}

	engine.GET("/u/:identifier", redirectProfile)
	engine.GET("/u/:identifier/rewind/:year", redirectProfile)

	for _, p := range []string{
		"/",
		"/c/:id",
		"/history",
		"/collections",
		"/collections/*path",
		"/catalog",
		"/catalog/*path",
		"/activities",
		"/rewind",
		"/rewind/*path",
		"/settings",
	} {
		engine.GET(p, redirectHome)
	}
}

// LogLevel is exported for cmd/pulsar.
func LogLevel() slog.Level { return platformapp.LogLevel() }
