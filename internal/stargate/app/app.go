// Package app owns the Stargate process bootstrap. It builds the shared core
// services, resolves the compiled-in module set and runs the HTTP and gRPC
// servers. cmd/stargate/main.go is deliberately thin.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/grpc"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	shareddiscovery "src.solsynth.dev/sosys/lighthouse/shared/platform/discovery"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	"src.solsynth.dev/sosys/stargate/actionlog"
	"src.solsynth.dev/sosys/stargate/auth"
	"src.solsynth.dev/sosys/stargate/broadcast"
	"src.solsynth.dev/sosys/stargate/config"
	"src.solsynth.dev/sosys/stargate/core"
	"src.solsynth.dev/sosys/stargate/db"
	"src.solsynth.dev/sosys/stargate/geo"
	"src.solsynth.dev/sosys/stargate/grpcclient"
	"src.solsynth.dev/sosys/stargate/grpcserver"
	"src.solsynth.dev/sosys/stargate/httpserver"
	"src.solsynth.dev/sosys/stargate/middleware"
	"src.solsynth.dev/sosys/stargate/migrate"
	"src.solsynth.dev/sosys/stargate/nats"
	"src.solsynth.dev/sosys/stargate/oauthconnections"
	"src.solsynth.dev/sosys/stargate/permission"
	presenceresolver "src.solsynth.dev/sosys/stargate/presence"
	redisclient "src.solsynth.dev/sosys/stargate/redis"
	"src.solsynth.dev/sosys/stargate/relationship"
	"src.solsynth.dev/sosys/stargate/seed"
	"src.solsynth.dev/sosys/stargate/spell"
	"src.solsynth.dev/sosys/stargate/store"
)

type modulesResponse struct {
	Modules      []module.Info `json:"modules"`
	Capabilities []string      `json:"capabilities"`
}

// Run boots Stargate with the supplied compiled-in modules.
func Run(parent context.Context, log *slog.Logger, factories []module.Factory[core.Services]) error {
	cfg, err := config.Load("")
	if err != nil {
		return err
	}

	resolution, err := module.Resolve(factories, cfg.Modules.Enabled, cfg.Modules.Disabled)
	if err != nil {
		return fmt.Errorf("resolve modules: %w", err)
	}
	for _, warning := range resolution.Warnings {
		log.Warn(warning)
	}
	log.Info("modules resolved", "enabled", enabledIDs(resolution))

	ctx, stop := signal.NotifyContext(parent, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	database, err := db.Connect(ctx, cfg.Database.DSN)
	if err != nil {
		return err
	}
	defer func() {
		if err := db.Close(database); err != nil {
			log.Error("close database", "error", err)
		}
	}()

	if err := migrate.Run(ctx, database); err != nil {
		return err
	}
	if err := module.MigrateSchema(ctx, database, resolution.Factories); err != nil {
		return err
	}

	rc, err := redisclient.Connect(ctx, cfg.Redis.Addr, cfg.Redis.Password, cfg.Redis.DB)
	if err != nil {
		log.Warn("redis unavailable; cache-backed features disabled", "error", err)
		rc = nil
	}
	nc, err := nats.Connect(ctx, cfg)
	if err != nil {
		log.Warn("nats unavailable; events disabled", "error", err)
	}

	st := store.New(database)

	jwtService, err := auth.NewJWTService(cfg)
	if err != nil {
		return err
	}

	var singleUser *auth.SingleUser
	if cfg.SingleUserEnabled() {
		singleUser, err = auth.NewSingleUser(cfg, jwtService)
		if err != nil {
			return err
		}
		log.Info("single-user auth provider enabled", "username", cfg.Auth.SingleUser.Username)
	}

	discoveryResolver, closeDiscovery := newDiscoveryResolver(cfg, log)
	if closeDiscovery != nil {
		defer closeDiscovery()
	}
	clients, err := grpcclient.NewClientsWithResolver(cfg, discoveryResolver)
	if err != nil {
		return err
	}
	defer clients.Close()
	clients.FilterServices(map[string]bool{
		"drive":   resolution.Enabled["app.solian.drive"],
		"wallet":  resolution.Enabled["app.solian.wallet.remote"],
		"pass":    resolution.Enabled["app.solian.pass"],
		"ring":    resolution.Enabled["app.solian.ring"],
		"blade":   resolution.Enabled["app.solian.blade"],
		"develop": resolution.Enabled["app.solian.develop"],
	})

	permService := permission.New(database)
	perkProvider := &grpcclient.WalletPerkProvider{Client: clients.Wallet, Permission: permService, Log: log}
	appProvider := &grpcclient.DevelopAppProvider{Client: clients.Develop, Cfg: cfg, Log: log}

	presence := auth.NewDevicePresence(st, clients.Blade, log)
	if clients.Blade == nil {
		log.Warn("blade integration disabled or unconfigured; online presence reports offline")
	}

	tokenAuth := auth.NewTokenAuthService(st, rc, jwtService, perkProvider, appProvider, log)
	if singleUser != nil {
		tokenAuth.SetSingleUser(singleUser)
	}
	logs := actionlog.New(database)
	logs.Publish = func(ctx context.Context, id uuid.UUID, accountID, action string, meta map[string]any, sessionID *string, occurredAt time.Time) {
		if err := nc.PublishActionLogTriggered(ctx, id.String(), accountID, action, meta, sessionID, occurredAt); err != nil {
			log.Warn("publish action log event", "action", action, "account_id", accountID, "error", err)
		}
	}
	geoService := geo.NewService(cfg.GeoIP.DatabasePath)
	authService := auth.NewAuthService(st, rc, cfg, geoService, jwtService, tokenAuth, nc, logs, log)
	middleware.SetSudoChecker(authService)

	toucher := middleware.NewLastSeenToucher(st, log)
	defer toucher.Close()

	if err := seed.Seed(ctx, database); err != nil {
		return err
	}

	var renewer middleware.TokenRenewer = authService
	if singleUser != nil {
		renewer = singleUser
	}

	authMw := middleware.Auth(middleware.AuthDeps{
		Token:        tokenAuth,
		Renewer:      renewer,
		Toucher:      toucher,
		CookieDomain: cfg.Auth.CookieDomain,
		CookieSecure: cfg.Auth.CookieSecure,
		Log:          log,
	})

	spellService := spell.NewService(st, rc, clients.Ring, cfg.SiteUrl, cfg, log)
	// A redeemed reset spell must end every session that predates it.
	spellService.SetSessionRevoker(authService)

	// Event consumers are owned by the modules whose tables they touch.
	if nc != nil {
		if resolution.Enabled["app.solian.id.accounts"] {
			go consumeAccountActivated(ctx, nc, st, rc, log)
			go consumeTestPassedGroupGrant(ctx, nc, permService, rc, log)
		}
		if resolution.Enabled["app.solian.id.profiles"] {
			go consumeProfileFieldUpdated(ctx, nc, st, log)
			go consumeLastActive(ctx, nc, st, log)
		}
	}

	srv := httpserver.New(cfg, authMw)
	api := srv.API()

	services := &core.Services{
		Config: cfg, DB: database, Store: st, Redis: rc, NATS: nc,
		JWT: jwtService, Auth: authService, Token: tokenAuth, SingleUser: singleUser,
		Perm: permService, Logs: logs, Spells: spellService, Geo: geoService,
		Presence: presence, Toucher: toucher, Clients: clients, Log: log,
	}
	// Presence resolver: the computed half of an account status (live
	// devices, idle state, viewer visibility). Independent of the social
	// graph, so it is built for every deployment; Redis and Blade degrade.
	services.PresenceResolver = presenceresolver.NewResolver(st, rc, presence)
	services.ConnectionTokens = oauthconnections.New(cfg, st, log)

	// The social graph is a module-owned table. Build its read service only
	// when the module is enabled: a disabled module leaves it nil, and the
	// gRPC relationship RPCs report Unimplemented rather than serving a
	// table that a fresh database never created.
	if resolution.Enabled["app.solian.id.relationships"] {
		services.Relationships = relationship.New(st, rc, log)
		// Passport's RelationshipExpiryJob (every 5 minutes) went away with
		// the table it swept, so the module owns the sweep now: without it a
		// timed block/mute never lapses and an unaccepted friend request
		// never resolves.
		services.Relationships.StartSweeper(ctx)
		// Passport's account-removal flow no longer deletes the relationship
		// rows (the table is not its own); it publishes
		// accounts.removal.confirmed and this consumer drops them.
		if nc != nil {
			go consumeAccountRemoval(ctx, nc, services.Relationships, log)
		}
	}

	// Websocket presence: Blade's connection events drive the idle-state
	// resolver and the friends-only status broadcast, and relayed
	// `status.idle` packets refine that idle state while connected.
	services.Broadcast = broadcast.New(nc, st, services.Relationships, services.PresenceResolver, rc, log)
	if nc != nil {
		go consumeWebSocketConnected(ctx, nc, services, log)
		go consumeWebSocketDisconnected(ctx, nc, services, log)
		go consumeWebSocketPassportPackets(ctx, nc, services, log)
	}
	// gRPC server. TLS mirrors DysonFS: when grpc.useTLS is set, certFile and
	// keyFile are required (self-signed fleet certs). When grpc.clientCAFile is
	// set the server additionally requires and verifies client certificates.
	grpcOpts := []grpc.ServerOption{}
	if cfg.GRPC.UseTLS {
		if cfg.GRPC.CertFile == "" || cfg.GRPC.KeyFile == "" {
			return fmt.Errorf("grpc tls requires grpc.certFile and grpc.keyFile")
		}
		creds, err := grpctls.Server(cfg.GRPC.CertFile, cfg.GRPC.KeyFile, cfg.GRPC.ClientCAFile)
		if err != nil {
			return fmt.Errorf("load grpc tls credentials: %w", err)
		}
		grpcOpts = append(grpcOpts, grpc.Creds(creds))
	}
	grpcSrv := grpc.NewServer(grpcOpts...)

	host := &module.Host[core.Services]{
		Core: services, Engine: srv.Engine, API: api, GRPC: grpcSrv,
		Ports: module.NewPortRegistry(), Enabled: resolution.Enabled,
		Settings: cfg.Modules.Settings, Log: log,
	}
	host.Ports.Select(cfg.Ports)

	registered := make([]module.Instance[core.Services], 0, len(resolution.Factories))
	instances := make([]namedInstance, 0, len(resolution.Factories))
	for _, factory := range resolution.Factories {
		instance := factory.New()
		if instance == nil {
			return fmt.Errorf("module %s returned a nil instance", factory.ID)
		}
		instances = append(instances, namedInstance{factory: factory, instance: instance})
	}

	// Port providers publish before any Configure so consumers can resolve
	// local or remote implementations regardless of registration order.
	for _, entry := range instances {
		if provider, ok := entry.instance.(module.PortProvider[core.Services]); ok {
			if err := provider.ProvidePorts(ctx, host); err != nil {
				return &module.BuildError{Module: entry.factory.ID, Err: err}
			}
		}
	}
	for _, entry := range instances {
		if err := entry.instance.Configure(ctx, host); err != nil {
			return &module.BuildError{Module: entry.factory.ID, Err: err}
		}
		registered = append(registered, entry.instance)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for i := len(registered) - 1; i >= 0; i-- {
			if err := registered[i].Stop(shutdownCtx); err != nil {
				log.Warn("stop module", "error", err)
			}
		}
	}()

	// Core surface: permissions and action logs are infrastructure, and the
	// capabilities service reflects the enabled module set.
	grpcserver.RegisterCore(grpcSrv, grpcserver.Deps{
		Store: st, Redis: rc, Auth: authService, Token: tokenAuth, JWT: jwtService,
		Perm: permService, Logs: logs, Cfg: cfg, Log: log, Presence: presence,
		Capabilities: module.Capabilities(resolution.Factories),
	})

	api.GET("/modules", func(c *gin.Context) {
		c.JSON(http.StatusOK, modulesResponse{
			Modules:      module.Infos(resolution.Factories, resolution.Enabled),
			Capabilities: module.Capabilities(resolution.Factories),
		})
	})

	if srv.WebError != nil {
		log.Warn("web SPA hosting disabled", "dist", cfg.Web.DistPath, "error", srv.WebError)
	} else if strings.TrimSpace(cfg.Web.DistPath) != "" {
		log.Info("web SPA hosted", "dist", cfg.Web.DistPath)
	}

	// Blade service discovery is an integration; without the module there is
	// no registration and no dependency on Blade.
	var discoveryReg *shareddiscovery.Registration
	files := cfg.ClientFiles()
	if resolution.Enabled["app.solian.blade"] && cfg.Discovery.Enabled && strings.TrimSpace(cfg.Discovery.Target) != "" {
		opts := shareddiscovery.Options{
			Service:      cfg.Discovery.Service,
			InstanceID:   cfg.Discovery.InstanceID,
			HttpEndpoint: cfg.Discovery.HttpEndpoint,
			GrpcEndpoint: cfg.Discovery.GrpcEndpoint,
			LeaseSeconds: cfg.Discovery.LeaseSeconds,
			Weight:       cfg.Discovery.Weight,
		}
		if opts.InstanceID == "" {
			opts.InstanceID = uuid.NewString()
		}
		if opts.HttpEndpoint == "" {
			opts.HttpEndpoint = "http://" + opts.Service + ":" + cfg.HTTP.Port
		}
		if opts.GrpcEndpoint == "" {
			opts.GrpcEndpoint = opts.Service + ":" + cfg.GRPC.Port
		}
		if err := shareddiscovery.Validate(opts); err != nil {
			return fmt.Errorf("discovery: %w", err)
		}
		conn, err := shareddiscovery.Dial(cfg.Discovery.Target, files)
		if err != nil {
			log.Warn("blade discovery unavailable; registration disabled", "target", cfg.Discovery.Target, "error", err)
		} else {
			defer conn.Close()
			discoveryReg = shareddiscovery.New(gen.NewDyServiceDiscoveryServiceClient(conn), opts, log)
			go discoveryReg.Run(ctx)
			log.Info("blade service discovery enabled",
				"service", opts.Service, "instance_id", opts.InstanceID, "target", cfg.Discovery.Target)
		}
	} else if resolution.Enabled["app.solian.blade"] && cfg.Discovery.Enabled {
		log.Warn("blade discovery enabled without a target; registration disabled")
	}

	errCh := make(chan error, 2)
	go func() {
		addr := ":" + cfg.HTTP.Port
		log.Info("http server listening", "addr", addr)
		errCh <- srv.Engine.Run(addr)
	}()
	go func() {
		addr := ":" + cfg.GRPC.Port
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			errCh <- err
			return
		}
		log.Info("grpc server listening", "addr", addr)
		errCh <- grpcSrv.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if discoveryReg != nil {
			discoveryReg.Deregister(shutdownCtx)
		}
		grpcSrv.GracefulStop()
		if nc != nil {
			nc.Close()
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

type namedInstance struct {
	factory  module.Factory[core.Services]
	instance module.Instance[core.Services]
}

func enabledIDs(resolution *module.Resolution[core.Services]) []string {
	ids := make([]string, 0, len(resolution.Factories))
	for _, factory := range resolution.Factories {
		ids = append(ids, factory.ID)
	}
	return ids
}

// newDiscoveryResolver wires Stargate's outbound gRPC clients to Blade's
// registry. The static [services] targets stay as fallbacks for services that
// have not registered yet, so turning discovery on never turns an integration
// off by accident.
func newDiscoveryResolver(cfg *config.Config, log *slog.Logger) (*shareddiscovery.Resolver, func()) {
	if cfg == nil || !cfg.Discovery.Enabled || strings.TrimSpace(cfg.Discovery.Target) == "" {
		return nil, nil
	}
	provider, err := shareddiscovery.NewRemoteProvider(cfg.Discovery.Target, cfg.ClientFiles())
	if err != nil {
		log.Warn("blade discovery resolver unavailable; using static [services] targets", "error", err)
		return nil, nil
	}
	bladeTarget := cfg.Services.Blade.GRPC
	if strings.TrimSpace(bladeTarget) == "" {
		bladeTarget = cfg.Discovery.Target
	}
	resolver := shareddiscovery.NewResolverWithAliases(provider, map[string]string{
		"wallet":  cfg.Services.Wallet.GRPC,
		"develop": cfg.Services.Develop.GRPC,
		"drive":   cfg.Services.Drive.GRPC,
		"pass":    cfg.Services.Pass.GRPC,
		"blade":   bladeTarget,
		"ring":    cfg.Services.Ring.GRPC,
		"pulsar":  cfg.Services.Pulsar.GRPC,
		"persona": cfg.Services.Persona.GRPC,
	}, map[string]string{"develop": "express", "express": "develop"})
	shareddiscovery.RegisterResolver(resolver)
	log.Info("blade discovery resolver enabled", "target", cfg.Discovery.Target)
	return resolver, func() { _ = provider.Close() }
}

// parseLogLevel maps the LOG_LEVEL env value to a slog level (default debug).
func parseLogLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "error":
		return slog.LevelError
	case "warn", "warning":
		return slog.LevelWarn
	case "info":
		return slog.LevelInfo
	default:
		return slog.LevelDebug
	}
}

// LogLevel is exported for cmd/stargate.
func LogLevel() slog.Level { return parseLogLevel(os.Getenv("LOG_LEVEL")) }
