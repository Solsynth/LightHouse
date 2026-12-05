package relay

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// proxyTestPNG is a body the standard sniffer classifies as image/png: only
// the signature matters, and the exact bytes prove the relay serves what the
// origin sent without re-encoding it.
var proxyTestPNG = []byte("\x89PNG\r\n\x1a\n" + "relay-proxy-test-image-bytes")

// newProxyTestFileServer builds a file server with the proxy enabled over a
// throwaway cache directory. The origin is never dialed by these tests: they
// swap proxyClient.Transport for a rewriter pointing at an httptest server.
func newProxyTestFileServer(t *testing.T, proxyMaxObjectBytes int64) (*FileServer, *Stats) {
	t.Helper()
	cfg := Config{Relay: RelayConfig{
		ID:         "test-relay",
		PublicHost: "relay-test.example",
		PublicPort: 443,
		Files: FilesConfig{
			Enabled:        true,
			Listen:         ":0",
			PublicBaseURL:  "https://cdn-jp.solian.app",
			Origin:         "https://api.example/drive",
			CacheDir:       t.TempDir(),
			CacheMaxBytes:  64 << 20,
			CacheTTL:       time.Minute,
			MaxObjectBytes: 8 << 20,
			RequestTimeout: 5 * time.Second,
			HealthPath:     "/health",
			Proxy: ProxyConfig{
				Enabled:              true,
				SigningKey:           proxyConformanceKey,
				MaxObjectBytes:       proxyMaxObjectBytes,
				MaxConcurrentFetches: 4,
			},
		},
	}}
	stats := NewStats()
	server, err := NewFileServer(cfg, stats)
	if err != nil {
		t.Fatalf("NewFileServer() error = %v", err)
	}
	return server, stats
}

// proxyTestTransport rewrites the signed third-party URL onto a local origin.
func proxyTestTransport(origin *url.URL) http.RoundTripper {
	return roundTripFunc(func(request *http.Request) (*http.Response, error) {
		clone := request.Clone(request.Context())
		clone.URL.Scheme = origin.Scheme
		clone.URL.Host = origin.Host
		clone.Host = origin.Host
		clone.Header.Set("Accept-Encoding", "identity")
		return http.DefaultTransport.RoundTrip(clone)
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func proxyTestSignedPath(t *testing.T, target string) string {
	t.Helper()
	canonical, ok := CanonicalProxyTarget(target)
	if !ok {
		t.Fatalf("test target %q is not canonical", target)
	}
	signature := base64.RawURLEncoding.EncodeToString(proxySignature([]byte(proxyConformanceKey), canonical))
	return proxyTestRawPath(canonical, signature)
}

func proxyTestRawPath(target, signature string) string {
	return proxyPathPrefix + signature + "/" + base64.RawURLEncoding.EncodeToString([]byte(target))
}

func proxyTestDo(t *testing.T, method, target string) (int, http.Header, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return response.StatusCode, response.Header, body
}

func TestProxyCachesSignedImage(t *testing.T) {
	var hits atomic.Int64
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=600")
		w.Header().Set("Content-Length", strconv.Itoa(len(proxyTestPNG)))
		_, _ = w.Write(proxyTestPNG)
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatalf("parse origin: %v", err)
	}

	server, stats := newProxyTestFileServer(t, 1<<20)
	server.proxyClient.Transport = proxyTestTransport(originURL)
	front := httptest.NewServer(server.Handler())
	defer front.Close()

	signed := front.URL + proxyTestSignedPath(t, "https://cdn.example/img.png")
	status, header, body := proxyTestDo(t, http.MethodGet, signed)
	if status != http.StatusOK {
		t.Fatalf("first GET status = %d, want 200", status)
	}
	if got := header.Get("Content-Type"); got != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", got)
	}
	if got := header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want *", got)
	}
	if got := header.Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
		t.Fatalf("Content-Security-Policy = %q", got)
	}
	if !bytes.Equal(body, proxyTestPNG) {
		t.Fatalf("body = %q, want the origin bytes", body)
	}
	if hits.Load() != 1 {
		t.Fatalf("origin hits = %d, want 1", hits.Load())
	}

	status, _, body = proxyTestDo(t, http.MethodGet, signed)
	if status != http.StatusOK {
		t.Fatalf("second GET status = %d, want 200", status)
	}
	if !bytes.Equal(body, proxyTestPNG) {
		t.Fatalf("second body = %q, want the origin bytes", body)
	}
	if hits.Load() != 1 {
		t.Fatalf("second GET refetched: origin hits = %d, want 1", hits.Load())
	}

	snapshot := stats.Snapshot()
	if snapshot.ProxyMisses != 1 || snapshot.ProxyHits != 1 {
		t.Fatalf("misses/hits = %d/%d, want 1/1", snapshot.ProxyMisses, snapshot.ProxyHits)
	}
	if snapshot.ProxyStored != 1 || snapshot.ProxyBytes != int64(len(proxyTestPNG)) {
		t.Fatalf("stored/bytes = %d/%d, want 1/%d", snapshot.ProxyStored, snapshot.ProxyBytes, len(proxyTestPNG))
	}
}

func TestProxyRejectsBadSignature(t *testing.T) {
	var hits atomic.Int64
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(proxyTestPNG)
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatalf("parse origin: %v", err)
	}

	server, stats := newProxyTestFileServer(t, 1<<20)
	server.proxyClient.Transport = proxyTestTransport(originURL)
	front := httptest.NewServer(server.Handler())
	defer front.Close()

	canonical, ok := CanonicalProxyTarget("https://cdn.example/img.png")
	if !ok {
		t.Fatalf("target is not canonical")
	}
	signature := base64.RawURLEncoding.EncodeToString(proxySignature([]byte(proxyConformanceKey), canonical))
	tampered := signature
	if tampered[0] == 'A' {
		tampered = "B" + tampered[1:]
	} else {
		tampered = "A" + tampered[1:]
	}

	status, _, _ := proxyTestDo(t, http.MethodGet, front.URL+proxyTestRawPath(canonical, tampered))
	if status != http.StatusForbidden {
		t.Fatalf("tampered signature status = %d, want 403", status)
	}
	if hits.Load() != 0 {
		t.Fatalf("origin was fetched for an unsigned target: hits = %d", hits.Load())
	}
	if got := stats.Snapshot().ProxyRejects; got != 1 {
		t.Fatalf("ProxyRejects = %d, want 1", got)
	}

	// A well-formed path with a signature for a different target must fail too.
	otherPath := proxyTestRawPath(canonical+"?other=1", signature)
	status, _, _ = proxyTestDo(t, http.MethodGet, front.URL+otherPath)
	if status != http.StatusForbidden {
		t.Fatalf("mismatched target status = %d, want 403", status)
	}
}

func TestProxyRejectsNonImage(t *testing.T) {
	var hits atomic.Int64
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("<html><body>not an image</body></html>"))
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatalf("parse origin: %v", err)
	}

	server, stats := newProxyTestFileServer(t, 1<<20)
	server.proxyClient.Transport = proxyTestTransport(originURL)
	front := httptest.NewServer(server.Handler())
	defer front.Close()

	target := "https://cdn.example/page.png"
	status, _, _ := proxyTestDo(t, http.MethodGet, front.URL+proxyTestSignedPath(t, target))
	if status != http.StatusUnsupportedMediaType {
		t.Fatalf("HTML under an image URL status = %d, want 415", status)
	}
	canonical, _ := CanonicalProxyTarget(target)
	if _, ok := server.cache.get("proxy:" + canonical); ok {
		t.Fatal("rejected object was cached")
	}
	if got := stats.Snapshot().ProxyStored; got != 0 {
		t.Fatalf("ProxyStored = %d, want 0", got)
	}
}

func TestProxyRejectsOversizedObject(t *testing.T) {
	var hits atomic.Int64
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", "2097152")
		_, _ = w.Write(proxyTestPNG)
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatalf("parse origin: %v", err)
	}

	server, _ := newProxyTestFileServer(t, 1<<20)
	server.proxyClient.Transport = proxyTestTransport(originURL)
	front := httptest.NewServer(server.Handler())
	defer front.Close()

	target := "https://cdn.example/huge.png"
	status, _, _ := proxyTestDo(t, http.MethodGet, front.URL+proxyTestSignedPath(t, target))
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized object status = %d, want 413", status)
	}
	canonical, _ := CanonicalProxyTarget(target)
	if _, ok := server.cache.get("proxy:" + canonical); ok {
		t.Fatal("oversized object was cached")
	}
}

func TestProxyBlocksPrivateTarget(t *testing.T) {
	server, _ := newProxyTestFileServer(t, 1<<20)
	front := httptest.NewServer(server.Handler())
	defer front.Close()

	// An arbitrary signature is enough: the literal is refused before verification.
	ipPath := proxyTestRawPath("http://127.0.0.1/x", base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
	if status, _, _ := proxyTestDo(t, http.MethodGet, front.URL+ipPath); status != http.StatusForbidden {
		t.Fatalf("127.0.0.1 status = %d, want 403", status)
	}

	// A DNS name that resolves to loopback is refused by the dial guard.
	localhostPath := proxyTestSignedPath(t, "http://localhost/x")
	if status, _, _ := proxyTestDo(t, http.MethodGet, front.URL+localhostPath); status != http.StatusForbidden {
		t.Fatalf("localhost status = %d, want 403", status)
	}

	// A non-default port is refused before any fetch.
	portPath := proxyTestRawPath("https://example.com:8443/x", base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
	if status, _, _ := proxyTestDo(t, http.MethodGet, front.URL+portPath); status != http.StatusForbidden {
		t.Fatalf("custom port status = %d, want 403", status)
	}
}

func TestProxyHeadAndOptions(t *testing.T) {
	var hits atomic.Int64
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", strconv.Itoa(len(proxyTestPNG)))
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(proxyTestPNG)))
		_, _ = w.Write(proxyTestPNG)
	}))
	defer origin.Close()
	originURL, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatalf("parse origin: %v", err)
	}

	server, _ := newProxyTestFileServer(t, 1<<20)
	server.proxyClient.Transport = proxyTestTransport(originURL)
	front := httptest.NewServer(server.Handler())
	defer front.Close()

	status, header, _ := proxyTestDo(t, http.MethodHead, front.URL+proxyTestSignedPath(t, "https://cdn.example/head.png"))
	if status != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", status)
	}
	if got := header.Get("Content-Type"); got != "image/png" {
		t.Fatalf("HEAD Content-Type = %q, want image/png", got)
	}
	if got := header.Get("Content-Length"); got != strconv.Itoa(len(proxyTestPNG)) {
		t.Fatalf("HEAD Content-Length = %q, want %d", got, len(proxyTestPNG))
	}
	if hits.Load() != 0 {
		t.Fatalf("HEAD fetched a body: hits = %d", hits.Load())
	}

	status, header, _ = proxyTestDo(t, http.MethodOptions, front.URL+proxyTestSignedPath(t, "https://cdn.example/head.png"))
	if status != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d, want 204", status)
	}
	if got := header.Get("Access-Control-Allow-Methods"); got != "GET, HEAD, OPTIONS" {
		t.Fatalf("Access-Control-Allow-Methods = %q", got)
	}
	if got := header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("OPTIONS Access-Control-Allow-Origin = %q, want *", got)
	}
}
