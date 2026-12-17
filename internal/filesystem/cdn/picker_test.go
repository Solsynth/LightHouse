package cdn

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"src.solsynth.dev/sosys/filesystem/config"
)

func TestRefreshKeepsOnlyHealthyFileRelays(t *testing.T) {
	payload := map[string]any{"relays": []map[string]any{
		{
			"id":     "jp-01",
			"weight": 2,
			"files":  map[string]any{"enabled": true, "base_url": "https://cdn-jp.solian.app/", "healthy": true},
		},
		{
			"id":    "eu-01",
			"files": map[string]any{"enabled": false, "base_url": "https://cdn-eu.solian.app", "healthy": true},
		},
		{
			"id":    "sg-01",
			"files": map[string]any{"enabled": true, "base_url": "https://cdn-sg.solian.app", "healthy": false},
		},
		{"id": "no-files"},
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer server.Close()

	service, err := New(config.CDNConfig{
		Enabled:         true,
		CatalogURL:      server.URL,
		RefreshInterval: time.Minute,
		RequestTimeout:  time.Second,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := service.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}

	if got := service.relayCount(); got != 1 {
		t.Fatalf("relay count = %d, want only the healthy file-enabled relay", got)
	}
	target, ok := service.FileURL("file-1", url.Values{"v": {"1"}})
	if !ok || target != "https://cdn-jp.solian.app/files/file-1?v=1" {
		t.Fatalf("FileURL() = %q, %v", target, ok)
	}
}

func TestFileURLIsStableForOneFileAndVariant(t *testing.T) {
	service := &Service{relays: []relay{
		{ID: "jp-01", Weight: 1, BaseURL: "https://cdn-jp.solian.app"},
		{ID: "eu-01", Weight: 2, BaseURL: "https://cdn-eu.solian.app"},
		{ID: "sg-01", Weight: 1, BaseURL: "https://cdn-sg.solian.app"},
	}}
	params := url.Values{"v": {"hash-1"}, "width": {"320"}}

	first, ok := service.FileURL("stable-file", params)
	if !ok {
		t.Fatal("FileURL() must resolve with relays present")
	}
	for range 50 {
		next, ok := service.FileURL("stable-file", params)
		if !ok || next != first {
			t.Fatalf("FileURL() = %q, %v; want the stable pick %q", next, ok, first)
		}
	}
}

func TestFileURLDistributesDifferentFiles(t *testing.T) {
	service := &Service{relays: []relay{
		{ID: "jp-01", Weight: 1, BaseURL: "https://cdn-jp.solian.app"},
		{ID: "eu-01", Weight: 1, BaseURL: "https://cdn-eu.solian.app"},
		{ID: "sg-01", Weight: 1, BaseURL: "https://cdn-sg.solian.app"},
	}}
	used := make(map[string]struct{})
	for i := range 200 {
		target, ok := service.FileURL(fmt.Sprintf("file-%d", i), nil)
		if !ok {
			t.Fatal("FileURL() must resolve with relays present")
		}
		base, _, _ := strings.Cut(target, "/files/")
		used[base] = struct{}{}
	}
	if len(used) < 2 {
		t.Fatalf("used relays = %v, want different files to spread across relays", used)
	}
}

func TestFileURLJoinsBaseURLWithPathPrefix(t *testing.T) {
	service := &Service{relays: []relay{
		{ID: "jp-01", Weight: 1, BaseURL: "https://cdn.example/prefix/"},
	}}
	target, ok := service.FileURL("file-1", nil)
	if !ok {
		t.Fatal("FileURL() must resolve")
	}
	if target != "https://cdn.example/prefix/files/file-1" {
		t.Fatalf("FileURL() = %q, want a single-slash join", target)
	}
}

func TestFileURLWithoutRelays(t *testing.T) {
	service := &Service{}
	if target, ok := service.FileURL("file-1", nil); ok || target != "" {
		t.Fatalf("FileURL() = %q, %v; want no URL without relays", target, ok)
	}
}

func TestNewValidatesCatalogConfig(t *testing.T) {
	base := config.CDNConfig{Enabled: true, CatalogURL: "https://api.solian.app/relays", RefreshInterval: time.Minute, RequestTimeout: time.Second}
	if _, err := New(base); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	for name, mutate := range map[string]func(*config.CDNConfig){
		"relative catalog": func(c *config.CDNConfig) { c.CatalogURL = "api.solian.app/relays" },
		"catalog query":    func(c *config.CDNConfig) { c.CatalogURL = "https://api.solian.app/relays?x=1" },
		"zero refresh":     func(c *config.CDNConfig) { c.RefreshInterval = 0 },
		"zero timeout":     func(c *config.CDNConfig) { c.RequestTimeout = 0 },
	} {
		cfg := base
		mutate(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func (s *Service) relayCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.relays)
}
