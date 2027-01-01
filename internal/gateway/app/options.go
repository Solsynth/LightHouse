// Package app holds the Blade gateway bootstrap: everything main used to
// inline after it parsed the environment and loaded the configuration. Run
// owns the router, the servers, and the shutdown sequence.
package app

import (
	"log/slog"

	"srv.solsynth.dev/sosys/gateway/config"
)

// Options carries what main derives from the environment before handing
// control to Run.
type Options struct {
	// Config is the gateway configuration main loaded from CONFIG_PATH.
	Config *config.Config
	// Logger is the process-wide logger main initialized.
	Logger *slog.Logger
	// Debug reports gin debug mode (GIN_MODE=debug); it gates the /debug/*
	// route groups.
	Debug bool
}
