// Command blade is the API gateway: it fronts the cluster's core services
// over HTTP and gRPC, runs the websocket gateway, and publishes health and
// relay discovery. Environment/flag parsing, logging, and configuration
// loading happen here; everything else lives in the app package.
package main

import (
	"context"
	"os"

	"github.com/gin-gonic/gin"
	"srv.solsynth.dev/sosys/gateway/app"
	"srv.solsynth.dev/sosys/gateway/config"
	"srv.solsynth.dev/sosys/gateway/logging"
)

func main() {
	pretty := os.Getenv("GIN_MODE") == "debug" || os.Getenv("ZEROLOG_PRETTY") == "true"
	logging.Init(pretty)

	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "configs/config.toml"
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		logging.Fatal("Failed to load config", "error", err)
	}

	logging.Log.Info("Starting Blade Gateway",
		"configPath", configPath,
		"routes", len(cfg.Routes))
	for _, route := range cfg.Routes {
		logging.Log.Info("Configured special route",
			"path", route.Path,
			"service", route.Service,
			"target", route.Target,
			"prefix", route.Prefix)
	}

	app.Run(context.Background(), app.Options{
		Config: cfg,
		Logger: logging.Log,
		Debug:  gin.Mode() == gin.DebugMode,
	})
}
