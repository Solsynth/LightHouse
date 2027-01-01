package app

import (
	"log/slog"
	"net"
	"strings"

	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/gateway/config"
	confighub "srv.solsynth.dev/sosys/gateway/confighub"
	discovery "srv.solsynth.dev/sosys/gateway/discovery"
	"srv.solsynth.dev/sosys/gateway/logging"
	"srv.solsynth.dev/sosys/gateway/wsgateway"
)

// setupGRPC starts the gateway's gRPC server when enabled, registering the
// websocket surface, relay discovery, and the config hub as configured. It
// returns nil when the server is disabled or has nothing to serve.
func setupGRPC(
	logger *slog.Logger,
	cfg *config.Config,
	wsService *wsgateway.Service,
	registry *discovery.Registry,
	redisClient *redis.Client,
	wsPushPublisher wsgateway.PushPublisher,
) *grpc.Server {
	if !cfg.GRPC.Enabled || (wsService == nil && registry == nil) {
		return nil
	}

	grpcAddr := ":" + cfg.GRPC.Port
	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		logging.Fatal("Failed to listen gRPC server", "error", err, "port", cfg.GRPC.Port)
	}

	grpcOpts := []grpc.ServerOption{}
	if cfg.GRPC.UseTLS {
		serverCredentials, err := grpctls.Server(cfg.GRPC.CertFile, cfg.GRPC.KeyFile, cfg.GRPC.ClientCAFile)
		if err != nil {
			logging.Fatal("Failed to load gRPC TLS credentials",
				"error", err,
				"certFile", cfg.GRPC.CertFile,
				"keyFile", cfg.GRPC.KeyFile,
				"clientCAFile", cfg.GRPC.ClientCAFile)
		}
		grpcOpts = append(grpcOpts, grpc.Creds(serverCredentials))
	}

	grpcSrv := grpc.NewServer(grpcOpts...)
	if wsService != nil {
		grpcWSService := wsgateway.NewGRPCService(wsService)
		grpcWSService.SetPushPublisher(wsPushPublisher)
		gen.RegisterWebSocketServiceServer(grpcSrv, grpcWSService)
	}
	if registry != nil {
		gen.RegisterDyServiceDiscoveryServiceServer(grpcSrv, discovery.NewGRPCService(registry))
	}
	if len(cfg.ConfigHub.Entries) > 0 {
		if redisClient == nil {
			logging.Fatal("configHub requires cache.redisUrl")
		}
		declared := make(map[string]config.EntryConfig, len(cfg.ConfigHub.Entries))
		for _, entry := range cfg.ConfigHub.Entries {
			name := strings.TrimSpace(entry.Name)
			if name == "" {
				logging.Fatal("configHub entry with empty name")
			}
			if _, clash := declared[name]; clash {
				logging.Fatal("configHub entry declared twice", "name", name)
			}
			declared[name] = config.EntryConfig{Secret: entry.Secret, Value: entry.Value}
		}
		store := confighub.NewStore(redisClient, cfg.ConfigHub.Prefix, declared)
		gen.RegisterDyConfigHubServiceServer(grpcSrv, confighub.NewGRPCService(store))
		logger.Info("Config hub enabled",
			"entries", len(cfg.ConfigHub.Entries),
			"prefix", cfg.ConfigHub.Prefix)
	}
	reflection.Register(grpcSrv)

	go func() {
		logger.Info("Starting gRPC server",
			"port", cfg.GRPC.Port,
			"tls", cfg.GRPC.UseTLS,
			"mtls", cfg.GRPC.UseTLS && cfg.GRPC.ClientCAFile != "")
		if err := grpcSrv.Serve(lis); err != nil {
			logging.Fatal("Failed to start gRPC server", "error", err)
		}
	}()

	return grpcSrv
}
