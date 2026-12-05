// Package core holds the Sphere service's shared service graph handed to
// modules. It is built once by package app and never imports the module
// registry, which keeps the dependency direction one-way:
// app -> core + module, modules -> core + module.
package core

import (
	"src.solsynth.dev/sosys/lighthouse/shared/platform/mediaproxy"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/config"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
)

// Services is the shared, already-constructed core graph. Modules must treat
// nil optional services as unavailable rather than assuming they exist.
type Services struct {
	*app.Env
	Config     *config.Config
	MediaProxy *mediaproxy.Service
}

// MediaURL rewrites a third-party image URL to a signed relay URL. It returns
// raw unchanged when no proxy is configured, so module tests need none.
func (s *Services) MediaURL(raw string) string {
	if s == nil || s.MediaProxy == nil {
		return raw
	}
	return s.MediaProxy.URL(raw)
}
