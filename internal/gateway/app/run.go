package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	eb "src.solsynth.dev/sosys/lighthouse/shared/pkg/eventbus"
	shareddiscovery "src.solsynth.dev/sosys/lighthouse/shared/platform/discovery"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"srv.solsynth.dev/sosys/gateway/capabilities"
	discovery "srv.solsynth.dev/sosys/gateway/discovery"
	"srv.solsynth.dev/sosys/gateway/health"
	"srv.solsynth.dev/sosys/gateway/logging"
	"srv.solsynth.dev/sosys/gateway/proxy"
	"srv.solsynth.dev/sosys/gateway/risk"
	"srv.solsynth.dev/sosys/gateway/routeinfo"
	"srv.solsynth.dev/sosys/gateway/wsgateway"
)

// Run boots the gateway described by opts and blocks until the process
// receives SIGINT/SIGTERM and every server has drained.
func Run(ctx context.Context, opts Options) {
	cfg := opts.Config
	logger := opts.Logger

	var redisClient *redis.Client
	if cfg.Cache.RedisURL != "" {
		opt, err := redis.ParseURL(cfg.Cache.RedisURL)
		if err != nil {
			logging.Fatal("Failed to parse Redis URL", "error", err, "redisUrl", cfg.Cache.RedisURL)
		}
		redisClient = redis.NewClient(opt)
	}

	var registry *discovery.Registry
	var relayCatalog *discovery.Catalog
	var relayAPI *discovery.RelayAPI
	var capabilityAggregator *capabilities.Aggregator
	coreServiceNames := cfg.Endpoints.CoreServiceNames
	if cfg.Discovery.Enabled {
		if redisClient == nil {
			logging.Fatal("Service discovery requires cache.redisUrl")
		}
		registry = discovery.NewRegistry(redisClient, cfg.Discovery.Prefix, time.Duration(cfg.Discovery.LeaseSeconds)*time.Second, cfg.Discovery.Aliases)
		relayCatalog = discovery.NewCatalog(registry, cfg.Discovery.RelayServiceName)
		relayAPI = discovery.NewRelayAPI(
			registry,
			cfg.Discovery.RelayServiceName,
			cfg.Discovery.RegistrationToken,
			time.Duration(cfg.Discovery.LeaseSeconds)*time.Second,
		)
		if strings.TrimSpace(cfg.Discovery.RegistrationToken) == "" {
			logger.Warn("discovery.registrationToken is empty; relay registration over the public HTTP entry is disabled")
		}
		// Readiness and /meta treat aliases as the services they point at.
		coreServiceNames = make([]string, 0, len(cfg.Endpoints.CoreServiceNames))
		for _, name := range cfg.Endpoints.CoreServiceNames {
			if canonical := registry.Canonical(name); canonical != "" {
				coreServiceNames = append(coreServiceNames, canonical)
			}
		}
		capabilityAggregator = capabilities.NewWithTLSConfig(registry, grpctls.Files{
			CAFile:   cfg.GRPC.CAFile,
			CertFile: cfg.GRPC.ClientCertFile,
			KeyFile:  cfg.GRPC.ClientKeyFile,
		}, coreServiceNames...)
		fallback := make(map[string]string, len(cfg.Services))
		for name, endpoint := range cfg.Services {
			fallback[name] = endpoint.Grpc
		}
		shareddiscovery.RegisterResolver(shareddiscovery.NewResolver(
			discovery.NewRegistryProvider(registry),
			fallback,
		))
		logger.Info("Enabled Redis-backed service discovery", "prefix", cfg.Discovery.Prefix)
	}

	store := health.NewReadinessStore(coreServiceNames)
	aggregator := health.NewAggregator(store, cfg, registry)

	go aggregator.Start(ctx)
	if capabilityAggregator != nil {
		go capabilityAggregator.Start(ctx)
	}

	proxyHandler := proxy.New(cfg, registry)

	riskController, err := risk.New(cfg, redisClient, logger)
	if err != nil && !errors.Is(err, risk.ErrDisabled) {
		logging.Fatal("Failed to initialize risk control", "error", err)
	}

	r := gin.New()
	// Blade resolves the client address itself (proxy.ResolveClientIP) for both
	// the forwarded headers and the access log, so gin must not trust any
	// client-supplied X-Forwarded-For: a spoofed value would otherwise reach
	// c.ClientIP() and any handler that uses it.
	if err := r.SetTrustedProxies(nil); err != nil {
		logging.Fatal("Failed to disable gin trusted proxy headers", "error", err)
	}
	r.Use(gin.Recovery())
	r.Use(gin.LoggerWithFormatter(accessLogFormatter(cfg.Proxy.TrustedProxyHops)))

	r.Use(cors.New(cors.Config{
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Length", "Content-Type", "Authorization", "X-Client-Ability", "User-Agent", risk.HeaderCaptchaToken},
		ExposeHeaders:    []string{"Content-Length", "X-Total", "X-NotReady", risk.HeaderCaptchaRequired, risk.HeaderCaptchaHeader},
		AllowCredentials: true,
		AllowOriginFunc: func(origin string) bool {
			return true
		},
		MaxAge: 12 * time.Hour,
	}))

	// The relay control plane and the health endpoint are mounted ahead of the
	// readiness gate on purpose: relays live outside the cluster network and
	// must be able to register, renew, and withdraw even while every core
	// service is down, and /health has to answer with a health document
	// (draft-inadarei-api-health-check-06) rather than the gate's generic 503.
	if relayAPI != nil {
		relayAPI.RegisterRoutes(r)
	}

	registerHealthRoutes(r, store, cfg)
	// Public route introspection: aliases and special routes, with the
	// service each path resolves to. Mounted ahead of the readiness gate so
	// it stays available while backends are degraded.
	r.GET("/.well-known/routes", routeinfo.Handler(cfg, registry))

	r.Use(health.ReadinessMiddleware(store))

	var wsService *wsgateway.Service
	var natsBus *eb.Bus
	var wsPushPublisher wsgateway.PushPublisher
	if cfg.WebSocket.Enabled {
		wsService, natsBus, wsPushPublisher = setupWebSocket(cfg, logger, r, registry, redisClient, opts.Debug)
	}

	proxyRoute := proxyHandler.Handler()
	if riskController != nil {
		proxyRoute = riskController.Handler(proxyRoute)
	}
	r.NoRoute(proxyRoute)

	r.GET("/config/site", func(c *gin.Context) {
		c.String(http.StatusOK, cfg.SiteURL)
	})

	r.GET("/meta", func(c *gin.Context) {
		if capabilityAggregator == nil {
			httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "service discovery is disabled", http.StatusServiceUnavailable))
			return
		}
		c.JSON(http.StatusOK, capabilityAggregator.Document())
	})

	registerRelaysRoute(r, relayCatalog, logger)

	addr := ":" + cfg.Server.Port
	srv := &http.Server{
		Addr:         addr,
		Handler:      r.Handler(),
		ReadTimeout:  cfg.Server.ReadTimeout * time.Second,
		WriteTimeout: cfg.Server.WriteTimeout * time.Second,
	}

	go func() {
		logger.Info("Starting HTTP server", "port", cfg.Server.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logging.Fatal("Failed to start server", "error", err)
		}
	}()

	grpcSrv := setupGRPC(logger, cfg, wsService, registry, redisClient, wsPushPublisher)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logging.Fatal("Server forced to shutdown", "error", err)
	}
	if grpcSrv != nil {
		gracefulStopped := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(gracefulStopped)
		}()

		select {
		case <-gracefulStopped:
		case <-shutdownCtx.Done():
			grpcSrv.Stop()
		}
	}
	if natsBus != nil {
		natsBus.Conn.Close()
	}
	if redisClient != nil {
		_ = redisClient.Close()
	}

	logger.Info("Server exited")
}
