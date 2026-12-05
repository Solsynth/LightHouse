package mediaproxy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newCatalogServer serves a relay catalog with one proxy-capable relay, one
// relay that only serves DysonFS files, and one unhealthy proxy relay.
func newCatalogServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"relays": []map[string]any{
				{
					"id":      "plain-01",
					"weight":  1,
					"healthy": true,
					"files": map[string]any{
						"enabled":  true,
						"healthy":  true,
						"base_url": "https://cdn-plain.example",
					},
				},
				{
					"id":      "proxy-01",
					"weight":  1,
					"healthy": true,
					"files": map[string]any{
						"enabled":  true,
						"healthy":  true,
						"base_url": "https://cdn-proxy.example/",
						"proxy":    true,
					},
				},
				{
					"id":      "unhealthy-01",
					"weight":  1,
					"healthy": true,
					"files": map[string]any{
						"enabled":  true,
						"healthy":  false,
						"base_url": "https://cdn-unhealthy.example",
						"proxy":    true,
					},
				},
			},
		})
	}))
	t.Cleanup(server.Close)
	return server
}

func newTestService(t *testing.T, catalogURL string) *Service {
	t.Helper()
	service, err := New(Config{
		Enabled:         true,
		CatalogURL:      catalogURL,
		SigningKey:      proxyConformanceKey,
		RefreshInterval: "30s",
		RequestTimeout:  "2s",
	}, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return service
}

func TestServiceURLSignsThroughProxyRelay(t *testing.T) {
	catalog := newCatalogServer(t)
	service := newTestService(t, catalog.URL)
	if err := service.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}

	raw := "https://cdn.example/a.jpg?x=1"
	signed := service.URL(raw)
	if !strings.HasPrefix(signed, "https://cdn-proxy.example/proxy/") {
		t.Fatalf("URL() = %q, want a signed URL on the proxy-capable relay", signed)
	}
	if strings.Contains(signed, "cdn-plain.example") || strings.Contains(signed, "cdn-unhealthy.example") {
		t.Fatalf("URL() = %q, want only the proxy-capable relay", signed)
	}

	canonical, ok := CanonicalProxyTarget(raw)
	if !ok {
		t.Fatalf("CanonicalProxyTarget(%q) rejected", raw)
	}
	expected := "https://cdn-proxy.example/proxy/" + Sign([]byte(proxyConformanceKey), canonical) + "/" + base64URL(canonical)
	if signed != expected {
		t.Fatalf("URL() = %q, want %q", signed, expected)
	}
	if got := service.Unwrap(signed); got != canonical {
		t.Fatalf("Unwrap(URL(raw)) = %q, want %q", got, canonical)
	}

	// Idempotent: a signed URL is never nested.
	if again := service.URL(signed); again != signed {
		t.Fatalf("URL(signed) = %q, want the input unchanged", again)
	}
}

func TestServiceURLSkipsUnproxyableTargets(t *testing.T) {
	catalog := newCatalogServer(t)
	service := newTestService(t, catalog.URL)
	if err := service.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}

	// A relay's own base host must not be proxied through itself.
	self := "https://cdn-proxy.example/files/abc"
	if got := service.URL(self); got != self {
		t.Fatalf("URL(relay host) = %q, want the input unchanged", got)
	}
	// Non-default ports, non-http(s) schemes and empty values are not proxyable.
	for _, raw := range []string{"https://cdn.example:8443/a.jpg", "ftp://cdn.example/a.jpg", ""} {
		if got := service.URL(raw); got != raw {
			t.Fatalf("URL(%q) = %q, want the input unchanged", raw, got)
		}
	}
}

func TestServiceDisabledReturnsRaw(t *testing.T) {
	service, err := New(Config{}, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	raw := "https://cdn.example/a.jpg"
	if got := service.URL(raw); got != raw {
		t.Fatalf("disabled URL() = %q, want the input unchanged", got)
	}
	if got := service.Unwrap(raw); got != raw {
		t.Fatalf("disabled Unwrap() = %q, want the input unchanged", got)
	}
	if err := service.Refresh(t.Context()); err != nil {
		t.Fatalf("disabled Refresh() error = %v", err)
	}
	service.Start(t.Context())

	var nilService *Service
	if got := nilService.URL(raw); got != raw {
		t.Fatalf("nil URL() = %q, want the input unchanged", got)
	}
}

func TestServiceKeepsSnapshotWhenRefreshFails(t *testing.T) {
	catalog := newCatalogServer(t)
	service := newTestService(t, catalog.URL)
	if err := service.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	signed := service.URL("https://cdn.example/a.jpg")
	if !strings.HasPrefix(signed, "https://cdn-proxy.example/proxy/") {
		t.Fatalf("URL() = %q, want a signed URL", signed)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failing.Close()

	service.catalogURL = failing.URL
	if err := service.Refresh(t.Context()); err == nil {
		t.Fatal("Refresh() must report a failing catalog")
	}
	if got := service.URL("https://cdn.example/a.jpg"); got != signed {
		t.Fatalf("URL() after a failed refresh = %q, want the previous snapshot %q", got, signed)
	}
}

func TestServiceWeightsPickDeterministically(t *testing.T) {
	relays := []relayTarget{
		{id: "a", weight: 1, base: "https://a.example", host: "a.example"},
		{id: "b", weight: 3, base: "https://b.example", host: "b.example"},
	}
	first := pickRelay(relays, "https://cdn.example/a.jpg")
	for range 8 {
		if got := pickRelay(relays, "https://cdn.example/a.jpg"); got.id != first.id {
			t.Fatalf("pickRelay is not deterministic: %q then %q", first.id, got.id)
		}
	}
	if got := pickRelay([]relayTarget{{id: "only", weight: 0, base: "https://only.example"}}, "x"); got.id != "only" {
		t.Fatalf("pickRelay(single) = %q", got.id)
	}
}

func TestServiceRejectsInvalidConfig(t *testing.T) {
	cases := map[string]Config{
		"short key": {
			Enabled: true, CatalogURL: "https://api.example/relays/files", SigningKey: "short",
		},
		"relative catalog": {
			Enabled: true, CatalogURL: "api.example/relays/files", SigningKey: proxyConformanceKey,
		},
		"catalog query": {
			Enabled: true, CatalogURL: "https://api.example/relays/files?x=1", SigningKey: proxyConformanceKey,
		},
		"bad refresh": {
			Enabled: true, CatalogURL: "https://api.example/relays/files", SigningKey: proxyConformanceKey,
			RefreshInterval: "soon",
		},
		"zero timeout": {
			Enabled: true, CatalogURL: "https://api.example/relays/files", SigningKey: proxyConformanceKey,
			RequestTimeout: "0s",
		},
	}
	for name, cfg := range cases {
		if _, err := New(cfg, nil); err == nil {
			t.Errorf("%s: New() must reject the configuration", name)
		}
	}

	// Empty durations fall back to the documented defaults.
	service, err := New(Config{
		Enabled:    true,
		CatalogURL: "https://api.example/relays/files",
		SigningKey: proxyConformanceKey,
	}, nil)
	if err != nil {
		t.Fatalf("New() with default durations error = %v", err)
	}
	if service.refresh != 30*time.Second || service.timeout != 5*time.Second {
		t.Fatalf("durations = %v/%v, want 30s/5s", service.refresh, service.timeout)
	}
}

func TestServiceStartRefreshesOnce(t *testing.T) {
	catalog := newCatalogServer(t)
	service := newTestService(t, catalog.URL)
	ctx, cancel := context.WithCancel(t.Context())
	service.Start(ctx)
	service.Start(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for {
		if strings.HasPrefix(service.URL("https://cdn.example/a.jpg"), "https://cdn-proxy.example/proxy/") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Start() never loaded the relay catalog")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
}

func base64URL(value string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}
