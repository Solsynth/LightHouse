// Package cdn discovers Blade's file-enabled relays and picks one per file so
// an anonymous file's URL is stable enough for each edge to cache it.
package cdn

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"src.solsynth.dev/sosys/filesystem/config"
	"src.solsynth.dev/sosys/filesystem/logging"
)

const maxCatalogBody = 1 << 20

// catalogResponse is the subset of GET /relays this service consumes.
type catalogResponse struct {
	Relays []catalogRelay `json:"relays"`
}

type catalogRelay struct {
	ID      string        `json:"id"`
	Weight  int32         `json:"weight"`
	Healthy bool          `json:"healthy"`
	Files   *catalogFiles `json:"files"`
}

type catalogFiles struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	Healthy bool   `json:"healthy"`
}

// relay is a normalized, file-enabled catalog entry.
type relay struct {
	ID      string
	Weight  int32
	BaseURL string
}

// Service refreshes the relay catalog and resolves a file to one relay.
type Service struct {
	cfg    config.CDNConfig
	client *http.Client

	mu       sync.RWMutex
	relays   []relay
	failed   bool
	cancel   context.CancelFunc
	starting sync.Once
	closing  sync.Once
}

// New validates the catalog configuration and builds the refresh client.
func New(cfg config.CDNConfig) (*Service, error) {
	catalog := strings.TrimSpace(cfg.CatalogURL)
	parsed, err := url.Parse(catalog)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("files.cdn.catalogUrl must be an absolute http(s) URL, got %q", cfg.CatalogURL)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("files.cdn.catalogUrl must not carry a query or fragment, got %q", cfg.CatalogURL)
	}
	if cfg.RefreshInterval <= 0 {
		return nil, fmt.Errorf("files.cdn.refreshInterval must be positive")
	}
	if cfg.RequestTimeout <= 0 {
		return nil, fmt.Errorf("files.cdn.requestTimeout must be positive")
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: cfg.TLSSkipVerify}
	client := &http.Client{Timeout: cfg.RequestTimeout, Transport: transport}

	return &Service{cfg: cfg, client: client}, nil
}

// Refresh fetches the catalog once. A failure keeps the previous snapshot so a
// transient gateway outage does not stop file links.
func (s *Service) Refresh(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(s.cfg.CatalogURL), nil)
	if err != nil {
		return err
	}
	response, err := s.client.Do(request)
	if err != nil {
		s.reportFailure(err)
		return err
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxCatalogBody))
		err := fmt.Errorf("relay catalog returned HTTP %d", response.StatusCode)
		s.reportFailure(err)
		return err
	}

	var payload catalogResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, maxCatalogBody)).Decode(&payload); err != nil {
		s.reportFailure(err)
		return fmt.Errorf("decode relay catalog: %w", err)
	}

	relays := make([]relay, 0, len(payload.Relays))
	for _, entry := range payload.Relays {
		if entry.Files == nil || !entry.Files.Enabled || !entry.Files.Healthy {
			continue
		}
		baseURL, ok := normalizeBaseURL(entry.Files.BaseURL)
		if !ok {
			continue
		}
		weight := entry.Weight
		if weight < 1 {
			weight = 1
		}
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			id = baseURL
		}
		relays = append(relays, relay{ID: id, Weight: weight, BaseURL: baseURL})
	}

	s.mu.Lock()
	s.relays = relays
	recovered := s.failed
	s.failed = false
	s.mu.Unlock()
	if recovered {
		logging.Log.Info().Int("relays", len(relays)).Msg("Relay catalog refresh recovered")
	}
	return nil
}

// Start refreshes immediately and then every RefreshInterval until ctx ends.
// It is idempotent.
func (s *Service) Start(ctx context.Context) {
	s.starting.Do(func() {
		runCtx, cancel := context.WithCancel(ctx)
		s.mu.Lock()
		s.cancel = cancel
		s.mu.Unlock()
		go func() {
			_ = s.Refresh(runCtx)
			ticker := time.NewTicker(s.cfg.RefreshInterval)
			defer ticker.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
					_ = s.Refresh(runCtx)
				}
			}
		}()
	})
}

// Close stops refreshing and releases idle connections.
func (s *Service) Close() {
	s.closing.Do(func() {
		s.mu.Lock()
		cancel := s.cancel
		s.cancel = nil
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		s.client.CloseIdleConnections()
	})
}

// FileURL returns the relay URL for one file and transform variant. It returns
// false when no file-enabled relay is currently known.
func (s *Service) FileURL(fileID string, params url.Values) (string, bool) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return "", false
	}
	s.mu.RLock()
	relays := append([]relay(nil), s.relays...)
	s.mu.RUnlock()
	if len(relays) == 0 {
		return "", false
	}

	chosen := pick(relays, fileID, params)
	base := strings.TrimRight(chosen.BaseURL, "/")
	target := base + "/files/" + url.PathEscape(fileID)
	if encoded := params.Encode(); encoded != "" {
		target += "?" + encoded
	}
	return target, true
}

// reportFailure logs only the transition into failure; a refresh every 30
// seconds must not flood the log while the gateway is down.
func (s *Service) reportFailure(err error) {
	s.mu.Lock()
	first := !s.failed
	s.failed = true
	s.mu.Unlock()
	if first {
		logging.Log.Warn().Err(err).Str("catalogUrl", s.cfg.CatalogURL).Msg("Relay catalog refresh failed")
	}
}

// relayCount reports the current snapshot size, for tests and diagnostics.
func (s *Service) relayCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.relays)
}
