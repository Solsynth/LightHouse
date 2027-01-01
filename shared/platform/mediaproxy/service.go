// Package mediaproxy signs third-party image URLs for Blade relays and picks
// the relay that serves them.
//
// Sphere, Pulsar and LightBeam's express rewrite every external avatar,
// artwork, thumbnail and attachment URL through this package so clients fetch
// images from the fleet's edge cache instead of the third party. It lives in
// the shared module because both the Lighthouse services and the LightBeam
// child modules need one implementation. Blade keeps its own copy of the wire
// contract in internal/gateway/relay/proxy_sign.go; the conformance tests on both
// sides pin the two implementations to the same bytes.
//
// A URL is usable only when signed with the shared secret, so a relay's proxy
// listener cannot be driven as an open proxy; the relay still guards the
// outbound fetch with its own SSRF, content-type and size rules.
//
// Signatures target-authenticate and do not expire: they are public image
// URLs, not user grants. Disabled, misconfigured or relay-less deployments
// return the original URL unchanged.
package mediaproxy

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// minSigningKeyBytes is the shared-secret floor: the relay enforces the
	// same minimum, so a shorter key would never be accepted.
	minSigningKeyBytes = 32
	// defaultRefreshInterval is how often the relay catalog is reloaded.
	defaultRefreshInterval = "30s"
	// defaultRequestTimeout bounds one catalog read.
	defaultRequestTimeout = "5s"
	// maxCatalogBytes bounds the catalog response body.
	maxCatalogBytes = 1 << 20
)

// Config is the [mediaProxy] block shared by Sphere, Pulsar and express.
type Config struct {
	Enabled         bool   `toml:"enabled"`
	CatalogURL      string `toml:"catalogUrl"`
	SigningKey      string `toml:"signingKey"`
	RefreshInterval string `toml:"refreshInterval"`
	RequestTimeout  string `toml:"requestTimeout"`
	TLSSkipVerify   bool   `toml:"tlsSkipVerify"`
}

// Validate checks a disabled-or-enabled configuration. A disabled block
// validates nothing so deployments can keep placeholder values around.
func (c Config) Validate() error {
	if !c.Enabled {
		return nil
	}
	parsed, err := url.Parse(strings.TrimSpace(c.CatalogURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("mediaProxy.catalogUrl must be an absolute http(s) URL, got %q", c.CatalogURL)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("mediaProxy.catalogUrl must not carry a query or fragment, got %q", c.CatalogURL)
	}
	if len(c.SigningKey) < minSigningKeyBytes {
		return fmt.Errorf("mediaProxy.signingKey must be at least %d bytes", minSigningKeyBytes)
	}
	if _, err := c.refreshInterval(); err != nil {
		return err
	}
	if _, err := c.requestTimeout(); err != nil {
		return err
	}
	return nil
}

func (c Config) refreshInterval() (time.Duration, error) {
	return parsePositiveDuration("mediaProxy.refreshInterval", c.RefreshInterval, defaultRefreshInterval)
}

func (c Config) requestTimeout() (time.Duration, error) {
	return parsePositiveDuration("mediaProxy.requestTimeout", c.RequestTimeout, defaultRequestTimeout)
}

func parsePositiveDuration(field, raw, fallback string) (time.Duration, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		value = fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", field, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be positive", field)
	}
	return parsed, nil
}

// relayTarget is one relay able to serve the signed proxy, as read from the
// gateway catalog.
type relayTarget struct {
	id     string
	weight int32
	base   string
	host   string
}

// Service signs proxy URLs against the currently known proxy-capable relays.
// It is safe for concurrent use and safe to call on a nil receiver.
type Service struct {
	cfg Config
	log *slog.Logger

	catalogURL string
	key        []byte
	refresh    time.Duration
	timeout    time.Duration
	client     *http.Client
	startOnce  sync.Once

	mu      sync.RWMutex
	relays  []relayTarget
	failing bool
}

// New builds the service. A disabled configuration yields a usable no-op
// service so callers need no branch of their own.
func New(cfg Config, log *slog.Logger) (*Service, error) {
	if log == nil {
		log = slog.Default()
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	service := &Service{cfg: cfg, log: log}
	if !cfg.Enabled {
		return service, nil
	}

	refresh, err := cfg.refreshInterval()
	if err != nil {
		return nil, err
	}
	timeout, err := cfg.requestTimeout()
	if err != nil {
		return nil, err
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.TLSSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	service.catalogURL = strings.TrimSpace(cfg.CatalogURL)
	service.key = []byte(cfg.SigningKey)
	service.refresh = refresh
	service.timeout = timeout
	service.client = &http.Client{Timeout: timeout, Transport: transport}
	return service, nil
}

// Validate re-checks the configuration the service was built with.
func (s *Service) Validate() error {
	if s == nil {
		return nil
	}
	return s.cfg.Validate()
}

// Start performs one synchronous catalog read, then reloads on the configured
// interval until ctx ends. A failed initial read leaves the service disabled
// for signing rather than failing the process: the first successful refresh
// starts proxying. Repeated calls are no-ops.
func (s *Service) Start(ctx context.Context) {
	if s == nil || !s.cfg.Enabled {
		return
	}
	s.startOnce.Do(func() {
		refreshCtx, cancel := context.WithTimeout(ctx, s.timeout)
		_ = s.Refresh(refreshCtx)
		cancel()
		go s.loop(ctx)
	})
}

func (s *Service) loop(ctx context.Context) {
	ticker := time.NewTicker(s.refresh)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.client.CloseIdleConnections()
			return
		case <-ticker.C:
			refreshCtx, cancel := context.WithTimeout(ctx, s.timeout)
			_ = s.Refresh(refreshCtx)
			cancel()
		}
	}
}

// relayCatalog is the subset of GET /relays/files this service reads.
type relayCatalog struct {
	Relays []relayCatalogEntry `json:"relays"`
}

type relayCatalogEntry struct {
	ID      string `json:"id"`
	Weight  int32  `json:"weight"`
	Healthy bool   `json:"healthy"`
	Files   *struct {
		Enabled bool   `json:"enabled"`
		Healthy bool   `json:"healthy"`
		BaseURL string `json:"base_url"`
		Proxy   bool   `json:"proxy"`
	} `json:"files"`
}

// Refresh reloads the relay snapshot. A failure keeps the previous snapshot and
// is logged only on the transition into failure, so a flapping catalog does not
// flood the log.
func (s *Service) Refresh(ctx context.Context) error {
	if s == nil || !s.cfg.Enabled {
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.catalogURL, nil)
	if err != nil {
		return s.fail(err)
	}
	request.Header.Set("Accept", "application/json")

	response, err := s.client.Do(request)
	if err != nil {
		return s.fail(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxCatalogBytes))
		return s.fail(fmt.Errorf("relay catalog answered HTTP %d", response.StatusCode))
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxCatalogBytes))
	if err != nil {
		return s.fail(err)
	}
	var catalog relayCatalog
	if err := json.Unmarshal(payload, &catalog); err != nil {
		return s.fail(err)
	}

	relays := make([]relayTarget, 0, len(catalog.Relays))
	for _, entry := range catalog.Relays {
		if target, ok := projectRelayTarget(entry); ok {
			relays = append(relays, target)
		}
	}

	s.mu.Lock()
	s.relays = relays
	s.failing = false
	s.mu.Unlock()
	return nil
}

func (s *Service) fail(err error) error {
	s.mu.Lock()
	first := !s.failing
	s.failing = true
	s.mu.Unlock()

	if first {
		s.log.Warn("Media proxy relay catalog refresh failed; keeping the previous snapshot",
			"url", s.catalogURL, "error", err)
	}
	return err
}

// projectRelayTarget keeps only relays that advertise a healthy file cache
// with the proxy capability and a usable base URL.
func projectRelayTarget(entry relayCatalogEntry) (relayTarget, bool) {
	if !entry.Healthy || entry.Files == nil {
		return relayTarget{}, false
	}
	if !entry.Files.Enabled || !entry.Files.Healthy || !entry.Files.Proxy {
		return relayTarget{}, false
	}
	base, ok := normalizeBaseURL(entry.Files.BaseURL)
	if !ok {
		return relayTarget{}, false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Hostname() == "" {
		return relayTarget{}, false
	}
	id := strings.TrimSpace(entry.ID)
	if id == "" {
		id = base
	}
	weight := entry.Weight
	if weight < 1 {
		weight = 1
	}
	return relayTarget{id: id, weight: weight, base: base, host: strings.ToLower(parsed.Hostname())}, true
}

// normalizeBaseURL accepts an absolute http(s) URL with no query or fragment
// and returns it without a trailing slash.
func normalizeBaseURL(raw string) (string, bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	return trimmed, true
}

// URL returns the signed relay URL for raw, or raw itself when the proxy is
// disabled, no proxy-capable relay is known, or raw is not a proxyable image.
func (s *Service) URL(raw string) string {
	if s == nil || !s.cfg.Enabled {
		return raw
	}
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	canonical, ok := CanonicalProxyTarget(raw)
	if !ok {
		return raw
	}
	// Already a proxy URL: never nest one relay in another.
	if s.Unwrap(raw) != raw {
		return raw
	}

	parsed, err := url.Parse(canonical)
	if err != nil {
		return raw
	}
	host := strings.ToLower(parsed.Hostname())

	s.mu.RLock()
	relays := s.relays
	s.mu.RUnlock()
	if len(relays) == 0 {
		return raw
	}
	for _, relay := range relays {
		if relay.host == host {
			return raw
		}
	}

	chosen := pickRelay(relays, canonical)
	if chosen.base == "" {
		return raw
	}
	encoded := base64.RawURLEncoding.EncodeToString([]byte(canonical))
	return chosen.base + proxyPathPrefix + Sign(s.key, canonical) + "/" + encoded
}

// Unwrap returns the original target of a relay proxy URL and raw unchanged for
// anything else. It does not verify the signature: this only canonicalizes a
// stored or wire value, and the relay is the only verifier.
func (s *Service) Unwrap(raw string) string {
	if s == nil {
		return raw
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return raw
	}
	index := strings.LastIndex(parsed.Path, proxyPathPrefix)
	if index < 0 {
		return raw
	}
	segments := strings.Split(parsed.Path[index+len(proxyPathPrefix):], "/")
	if len(segments) != 2 || segments[0] == "" || segments[1] == "" {
		return raw
	}
	decoded, err := base64.RawURLEncoding.DecodeString(segments[1])
	if err != nil || len(decoded) == 0 {
		return raw
	}
	target, err := url.Parse(string(decoded))
	if err != nil || !target.IsAbs() || target.Hostname() == "" {
		return raw
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return raw
	}
	return string(decoded)
}

// pickRelay selects a relay with weighted rendezvous hashing, duplicating the
// rule DysonFS uses (internal/filesystem/cdn/picker.go) so one image lands on
// one edge. The filesystem module cannot be imported here.
func pickRelay(relays []relayTarget, canonical string) relayTarget {
	best := relays[0]
	bestScore := math.Inf(-1)

	for _, candidate := range relays {
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(candidate.id))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write([]byte(canonical))

		fraction := float64(hash.Sum64()) / float64(math.MaxUint64)
		if fraction <= 0 {
			fraction = math.SmallestNonzeroFloat64
		}
		weight := candidate.weight
		if weight < 1 {
			weight = 1
		}
		score := float64(weight) / -math.Log(fraction)
		if score > bestScore {
			best = candidate
			bestScore = score
		}
	}
	return best
}
