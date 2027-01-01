package app

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	dyauth "src.solsynth.dev/sosys/lighthouse/shared/pkg/auth"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/cache"
	eb "src.solsynth.dev/sosys/lighthouse/shared/pkg/eventbus"
	shareddiscovery "src.solsynth.dev/sosys/lighthouse/shared/platform/discovery"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/gateway/config"
	discovery "srv.solsynth.dev/sosys/gateway/discovery"
	"srv.solsynth.dev/sosys/gateway/logging"
	"srv.solsynth.dev/sosys/gateway/wsgateway"
)

// setupWebSocket wires the websocket gateway onto r and returns the live
// service, its NATS bus (nil when NATS is not configured), and the push
// publisher backing the gRPC surface.
func setupWebSocket(
	cfg *config.Config,
	logger *slog.Logger,
	r *gin.Engine,
	registry *discovery.Registry,
	redisClient *redis.Client,
	debug bool,
) (*wsgateway.Service, *eb.Bus, wsgateway.PushPublisher) {
	authService := cfg.WebSocket.AuthService
	authGrpcTarget := config.GetServiceGrpc(authService)
	if registry != nil {
		// Follow the registry so the auth service can move without a Blade
		// config change. The static [services] entry remains the resolver
		// fallback until the instance registers and passes its health check.
		authGrpcTarget = shareddiscovery.Target(authService)
	}
	if authGrpcTarget == "" {
		logging.Fatal("WebSocket gateway enabled but auth service gRPC target is missing", "authService", authService)
	}

	authenticator, err := dyauth.NewGrpcTokenAuthenticator(dyauth.GrpcAuthDialConfig{
		Target:        authGrpcTarget,
		UseTLS:        cfg.WebSocket.AuthUseTLS,
		TLSSkipVerify: cfg.WebSocket.AuthTLSSkipVerify,
		TLSServerName: cfg.WebSocket.AuthTLSServerName,
		CAFile:        cfg.GRPC.CAFile,
		CertFile:      cfg.GRPC.ClientCertFile,
		KeyFile:       cfg.GRPC.ClientKeyFile,
	})
	if err != nil {
		logging.Fatal("Failed to initialize websocket token authenticator",
			"error", err,
			"authService", authService,
			"grpcTarget", authGrpcTarget)
	}

	// Initialize cache service
	var cacheSvc cache.CacheService
	if redisClient != nil {
		cacheSvc = cache.NewRedisCacheService(redisClient)
		logger.Info("Using Redis cache for auth sessions", "redisUrl", cfg.Cache.RedisURL)
	} else {
		cacheSvc = cache.NewMemoryCacheService(10000)
		logger.Info("Using in-memory LRU cache for auth sessions")
	}

	// Wrap authenticator with session caching
	cachedAuth := dyauth.NewCachedTokenAuthenticator(authenticator, cacheSvc)

	// Initialize profile service gRPC connection
	profileService := cfg.WebSocket.ProfileService
	profileGrpcTarget := config.GetServiceGrpc(profileService)
	if registry != nil {
		profileGrpcTarget = shareddiscovery.Target(profileService)
	}
	if profileGrpcTarget == "" {
		logging.Fatal("WebSocket gateway enabled but profile service gRPC target is missing", "profileService", profileService)
	}

	profileTarget, profileUseTLS := dyauth.NormalizeAuthGRPCTarget(profileGrpcTarget, cfg.WebSocket.ProfileUseTLS)
	var profileCredentials credentials.TransportCredentials
	if profileUseTLS {
		profileCredentials, err = grpctls.Client(grpctls.Files{
			CAFile:     cfg.GRPC.CAFile,
			CertFile:   cfg.GRPC.ClientCertFile,
			KeyFile:    cfg.GRPC.ClientKeyFile,
			ServerName: cfg.WebSocket.ProfileTLSServerName,
		})
		if err != nil {
			logging.Fatal("Failed to load profile service TLS credentials", "error", err, "target", profileGrpcTarget)
		}
	} else {
		profileCredentials = insecure.NewCredentials()
	}
	profileGrpcConn, err := grpc.Dial(profileTarget, grpc.WithTransportCredentials(profileCredentials))
	if err != nil {
		logging.Fatal("Failed to dial profile service", "error", err, "target", profileGrpcTarget)
	}
	profileClient := gen.NewDyProfileServiceClient(profileGrpcConn)

	wsCfg := wsgateway.Config{
		KeepAliveInterval: time.Duration(cfg.WebSocket.KeepAliveSeconds) * time.Second,
		MaxMessageBytes:   cfg.WebSocket.MaxMessageBytes,
		DefaultNamespace:  cfg.WebSocket.DefaultNamespace,
	}

	var forwarder wsgateway.UnknownPacketForwarder
	var eventPublisher wsgateway.ConnectionEventPublisher
	var natsBus *eb.Bus
	var wsPushPublisher wsgateway.PushPublisher
	natsURL := cfg.NATS.URL
	if natsURL != "" {
		natsBus, err = connectNATSWithRetry(logger, natsURL)
		if err != nil {
			logging.Fatal("Failed to connect to NATS", "error", err, "natsURL", natsURL)
		}
		natsForwarder := wsgateway.NewNatsForwarder(natsBus.Conn, wsgateway.NATSForwarderConfig{
			SubjectPrefix: cfg.NATS.WebSocketSubjectPrefix,
		})
		forwarder = natsForwarder
		eventPublisher = natsForwarder
		wsPushPublisher = wsgateway.NewNATSPushPublisher(natsBus.Conn, cfg.NATS.WebSocketSubjectPrefix)
		logger.Info("Enabled websocket NATS forwarding and connection events",
			"natsURL", natsURL,
			"subjectPrefix", cfg.NATS.WebSocketSubjectPrefix)
	} else {
		logger.Warn("NATS URL is empty; websocket unknown packet forwarding and connection events are disabled")
	}

	wsService := wsgateway.NewService(wsCfg, nil, forwarder, eventPublisher, cachedAuth, cacheSvc, profileClient)
	if redisClient != nil {
		wsService.SetPresence(wsgateway.NewRedisPresenceStore(redisClient, "", 2*time.Minute))
		logger.Info("Enabled Redis-backed websocket presence")
	} else {
		logger.Warn("Redis is not configured; websocket presence remains local to each gateway replica")
	}
	if cfg.WebSocket.AckTracking {
		if redisClient == nil {
			logger.Warn("ack tracking disabled: redis is not configured")
		} else {
			ackTracker := wsgateway.NewRedisAckTracker(
				redisClient,
				time.Duration(cfg.WebSocket.AckRetentionSeconds)*time.Second,
				cfg.WebSocket.AckMaxPending,
			)
			wsService.SetAckTracker(ackTracker)
			wsService.SetAckRetryInterval(time.Duration(cfg.WebSocket.AckRetrySeconds) * time.Second)
			wsService.SetAckMaxAttempts(cfg.WebSocket.AckMaxAttempts)
			go wsService.RunAckReconciler(context.Background())
			logger.Info("Enabled websocket push ack tracking",
				"ackRetrySeconds", cfg.WebSocket.AckRetrySeconds,
				"ackRetentionSeconds", cfg.WebSocket.AckRetentionSeconds,
				"ackMaxPending", cfg.WebSocket.AckMaxPending,
				"ackMaxAttempts", cfg.WebSocket.AckMaxAttempts)
		}
	}
	if natsBus != nil {
		if _, err := wsgateway.SubscribeWebSocketPushes(natsBus.Conn, cfg.NATS.WebSocketSubjectPrefix, wsService); err != nil {
			logging.Fatal("Failed to subscribe to websocket push events", "error", err)
		}
		if _, err := wsgateway.SubscribeAuthSessionRevocations(natsBus.Conn, wsService); err != nil {
			logging.Fatal("Failed to subscribe to auth session revocation events", "error", err)
		}
		logger.Info("Subscribed to auth session revocation events",
			"subject", wsgateway.AuthSessionRevokedSubject)
	}
	wsHandler := wsgateway.NewHttpHandler(cachedAuth, wsService, wsCfg, cacheSvc, profileClient)
	wsHandler.SetPushPublisher(wsPushPublisher)
	if redisClient != nil {
		wsHandler.SetAppListenerPresence(wsgateway.NewRedisAppListenerStore(redisClient, ""))
	}
	r.GET(cfg.WebSocket.Path, wsHandler.Handle)

	// HTTP ingress of the realtime gateway, next to the websocket relay:
	// writing packets and listening to accounts over SSE, both claim-gated
	// (websocket.write / websocket.listen).
	realtimeBase := strings.TrimSpace(cfg.WebSocket.RealtimeBasePath)
	if realtimeBase == "" {
		realtimeBase = "/realtime"
	}
	r.POST(realtimeBase+"/write", wsHandler.HandleRealtimeWrite)
	r.GET(realtimeBase+"/listen", wsHandler.HandleRealtimeListen)
	r.POST(realtimeBase+"/listen", wsHandler.HandleRealtimeListen)
	r.GET(realtimeBase+"/listeners", wsHandler.HandleRealtimeListeners)
	logger.Info("Enabled realtime gateway HTTP ingress", "basePath", realtimeBase)

	if debug {
		registerDebugWebsocketRoutes(logger, r, wsService, cfg.WebSocket.Path)
	}

	logger.Info("Registered websocket gateway route",
		"path", cfg.WebSocket.Path,
		"authService", authService,
		"authGrpcTarget", authGrpcTarget,
		"authUseTLS", cfg.WebSocket.AuthUseTLS,
		"authTLSSkipVerify", cfg.WebSocket.AuthTLSSkipVerify,
		"authTLSServerName", cfg.WebSocket.AuthTLSServerName,
		"maxMessageBytes", cfg.WebSocket.MaxMessageBytes)

	return wsService, natsBus, wsPushPublisher
}
