// Command relay runs a Blade L4 relay node: it terminates no TLS, it just
// routes connections by the SNI in the ClientHello and copies bytes to an
// origin, while announcing itself to Blade's service registry.
package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"srv.solsynth.dev/sosys/gateway/logging"
	"srv.solsynth.dev/sosys/gateway/relay"
)

const (
	shutdownTimeout  = 5 * time.Second
	statsLogInterval = time.Minute
)

func main() {
	pretty := os.Getenv("ZEROLOG_PRETTY") == "true"
	logging.Init(pretty)

	configPath := os.Getenv("RELAY_CONFIG_PATH")
	if configPath == "" {
		configPath = "configs/relay.toml"
	}

	cfg, err := relay.Load(configPath)
	if err != nil {
		logging.Fatal("Failed to load relay config", "error", err, "configPath", configPath)
	}

	upstreams := make(map[string]string, len(cfg.Relay.Upstreams))
	for _, rule := range cfg.Relay.Upstreams {
		upstreams[rule.SNI] = rule.Target
	}
	args := []any{"configPath", configPath, "id", cfg.Relay.ID, "apiEnabled", cfg.Relay.APIOn()}
	if cfg.Relay.APIOn() {
		args = append(args,
			"listen", cfg.Relay.Listen,
			"publicAddress", cfg.Relay.PublicAddress(),
			"upstreams", upstreams,
			"defaultUpstream", cfg.Relay.DefaultUpstream)
	}
	logging.Log.Info("Starting Blade relay node", args...)

	stats := relay.NewStats()
	var server *relay.Server
	if cfg.Relay.APIOn() {
		listener, err := net.Listen("tcp", cfg.Relay.Listen)
		if err != nil {
			logging.Fatal("Failed to listen for relay connections", "error", err, "listen", cfg.Relay.Listen)
		}
		server, err = relay.NewServer(*cfg, stats)
		if err != nil {
			logging.Fatal("Failed to build relay server", "error", err)
		}
		go func() {
			logging.Log.Info("Relay is accepting connections", "listen", cfg.Relay.Listen)
			if err := server.Serve(listener); err != nil {
				logging.Fatal("Relay server stopped", "error", err)
			}
		}()
	}
	var fileServer *relay.FileServer
	var filesListener net.Listener
	if cfg.Relay.Files.Enabled {
		fileServer, err = relay.NewFileServer(*cfg, stats)
		if err != nil {
			logging.Fatal("Failed to build relay file server", "error", err)
		}
		filesListener, err = net.Listen("tcp", cfg.Relay.Files.Listen)
		if err != nil {
			logging.Fatal("Failed to listen for file cache requests", "error", err, "listen", cfg.Relay.Files.Listen)
		}
		logging.Log.Info("Relay file cache is accepting requests", "filesListen", cfg.Relay.Files.Listen, "filesPublicBaseUrl", cfg.Relay.Files.PublicBaseURL, "filesOrigin", cfg.Relay.Files.Origin, "filesCacheDir", cfg.Relay.Files.CacheDir)
		go func() {
			if err := fileServer.Serve(filesListener); err != nil {
				logging.Fatal("Relay file server stopped", "error", err)
			}
		}()
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go logCounters(ctx, stats)

	var registration *relay.Registration
	if cfg.Discovery.Enabled {
		var health relay.HealthFunc
		if cfg.Relay.APIOn() {
			health = func(ctx context.Context) map[string]string {
				return relay.UpstreamFailures(*cfg, cfg.Relay.DialTimeout)
			}
		}
		registration, err = relay.NewRegistration(*cfg, health)
		if err != nil {
			logging.Fatal("Failed to build the discovery client", "error", err, "url", cfg.Discovery.URL)
		}
		registration.SetMetrics(func() relay.RelayMetrics {
			metrics := relay.RelayMetrics{
				UptimeSeconds: stats.UptimeSeconds(),
				StatsSnapshot: stats.Snapshot(),
			}
			cacheBytes, cacheEntries, cacheMax := fileServer.CacheStats()
			metrics.FileCacheBytes = cacheBytes
			metrics.FileCacheEntries = int64(cacheEntries)
			metrics.FileCacheMaxBytes = cacheMax
			return metrics
		})
		go registration.Run(ctx)
		logging.Log.Info("Announcing this relay to the Blade catalog over the public entry", "url", cfg.Discovery.URL, "instance", cfg.Relay.ID)
	} else {
		logging.Log.Warn("Relay discovery is disabled; this relay will not be listed by Blade")
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logging.Log.Info("Shutting down relay...")

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()

	// Stop renewing first, then stop accepting and drop live connections, then
	// withdraw the registration so clients stop discovering this node.
	cancel()
	if server != nil {
		if err := server.Shutdown(shutdownCtx); err != nil {
			logging.Log.Warn("Relay server shutdown was incomplete", "error", err)
		}
	}
	if fileServer != nil {
		if err := fileServer.Shutdown(shutdownCtx); err != nil {
			logging.Log.Warn("Relay file server shutdown was incomplete", "error", err)
		}
		logging.Log.Info("Relay file cache stopped", "filesListen", cfg.Relay.Files.Listen, "filesPublicBaseUrl", cfg.Relay.Files.PublicBaseURL, "filesOrigin", cfg.Relay.Files.Origin, "filesCacheDir", cfg.Relay.Files.CacheDir)
	}
	if registration != nil {
		registration.Deregister(shutdownCtx)
	}

	writeCounters(stats)
	logging.Log.Info("Relay exited")
}

// logCounters writes one counter snapshot now and then one per statsLogInterval
// until ctx ends. The node has no status listener, so this log line is the only
// view of live relayed traffic.
func logCounters(ctx context.Context, stats *relay.Stats) {
	writeCounters(stats)
	ticker := time.NewTicker(statsLogInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			writeCounters(stats)
		}
	}
}

// writeCounters emits the current counters as one log line.
func writeCounters(stats *relay.Stats) {
	snapshot := stats.Snapshot()
	logging.Log.Info("Relay counters", "active", snapshot.Active, "accepted", snapshot.Accepted, "rejected", snapshot.Rejected, "sniRejects", snapshot.SNIRejects, "dialErrors", snapshot.DialErrors, "bytesUp", snapshot.BytesUp, "bytesDown", snapshot.BytesDown, "fileHits", snapshot.FileHits, "fileMisses", snapshot.FileMisses, "fileStored", snapshot.FileStored, "fileBytes", snapshot.FileBytes, "fileErrors", snapshot.FileErrors, "proxyHits", snapshot.ProxyHits, "proxyMisses", snapshot.ProxyMisses, "proxyStored", snapshot.ProxyStored, "proxyBytes", snapshot.ProxyBytes, "proxyErrors", snapshot.ProxyErrors, "proxyRejects", snapshot.ProxyRejects, "uptimeSeconds", stats.UptimeSeconds())
}
