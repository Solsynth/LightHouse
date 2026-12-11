// Package edgerequester is the Go client of the shared Cloudflare task worker
// (shared/platform/edgeworker). It relays outbound HTTP tasks — OpenGraph link
// fetches and ActivityPub deliveries — to the worker so a service's own IP
// never talks to remote hosts directly. Sphere wires it up under [edgeWorker];
// every call site keeps a local fallback, so a down or over-quota worker only
// degrades to direct fetching.
//
// The worker is a blind relay: the caller signs the real request (ActivityPub
// HTTP signatures cover the inbox request-target and host), and the worker
// forwards the signed bytes verbatim. The worker authenticates the Go caller
// with its own HMAC contract instead.
package edgerequester

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// defaultTimeout bounds one task round-trip when edgeWorker.timeout is unset.
	defaultTimeout = "10s"
)

// Config is the [edgeWorker] block.
type Config struct {
	// Target is the worker's base URL. An empty target disables the worker:
	// every fetch and delivery stays local.
	Target string `toml:"target"`
	// Secret is the shared HMAC secret; identical to the worker's
	// TASK_HMAC_SECRET.
	Secret string `toml:"secret"`
	// Timeout bounds one task round-trip.
	Timeout string `toml:"timeout"`
}

// Enabled reports whether the worker should be used. Both the target and the
// secret are required; a target without a secret would be rejected by the
// worker's own configuration anyway.
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.Target) != "" && strings.TrimSpace(c.Secret) != ""
}

// Validate checks a disabled-or-enabled configuration. A disabled block
// validates nothing so deployments can keep placeholder values around.
func (c Config) Validate() error {
	target := strings.TrimSpace(c.Target)
	if target == "" {
		return nil
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("edgeWorker.target must be an absolute http(s) URL, got %q", c.Target)
	}
	if strings.TrimSpace(c.Secret) == "" {
		return fmt.Errorf("edgeWorker.secret must be set when edgeWorker.target is configured")
	}
	if _, err := c.timeout(); err != nil {
		return err
	}
	return nil
}

func (c Config) timeout() (time.Duration, error) {
	value := strings.TrimSpace(c.Timeout)
	if value == "" {
		value = defaultTimeout
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("edgeWorker.timeout: %w", err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("edgeWorker.timeout must be positive")
	}
	return parsed, nil
}
