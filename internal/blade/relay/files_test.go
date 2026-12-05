package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// countingOrigin is the fake DysonFS file origin: it counts per-path hits and
// answers ETag conditionals so the cache's revalidation path is observable.
type countingOrigin struct {
	mu     sync.Mutex
	hits   map[string]int
	bodies map[string]string
	etag   string
}

func newCountingOrigin() *countingOrigin {
	return &countingOrigin{hits: make(map[string]int), bodies: make(map[string]string), etag: `"v1"`}
}

func (o *countingOrigin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/health" {
		w.WriteHeader(http.StatusOK)
		return
	}
	o.mu.Lock()
	o.hits[r.URL.Path]++
	body, ok := o.bodies[r.URL.Path]
	etag := o.etag
	o.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if etag != "" && r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = io.WriteString(w, body)
}

func (o *countingOrigin) hitCount(path string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.hits[path]
}

func newFilesTestServer(t *testing.T, origin *countingOrigin, publicBase string, tune func(*FilesConfig)) (*FileServer, *httptest.Server) {
	t.Helper()
	originServer := httptest.NewServer(origin)
	t.Cleanup(originServer.Close)

	cfg := validConfig()
	cfg.Relay.Files = FilesConfig{
		Enabled:        true,
		Listen:         "127.0.0.1:0",
		PublicBaseURL:  publicBase,
		Origin:         originServer.URL,
		CacheDir:       t.TempDir(),
		CacheMaxBytes:  1 << 20,
		CacheTTL:       time.Hour,
		MaxObjectBytes: 1 << 19,
		RequestTimeout: 2 * time.Second,
		HealthPath:     "/health",
	}
	if tune != nil {
		tune(&cfg.Relay.Files)
	}
	server, err := NewFileServer(*cfg, NewStats())
	if err != nil {
		t.Fatalf("NewFileServer() error = %v", err)
	}
	front := httptest.NewServer(server.Handler())
	t.Cleanup(front.Close)
	return server, front
}

func getBody(t *testing.T, url string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return response, string(body)
}

func TestFileServerCachesOriginObject(t *testing.T) {
	origin := newCountingOrigin()
	origin.bodies["/files/abc"] = "hello world"
	server, front := newFilesTestServer(t, origin, "https://cdn.example", nil)

	response, body := getBody(t, front.URL+"/files/abc", nil)
	if response.StatusCode != http.StatusOK || body != "hello world" {
		t.Fatalf("first GET = %d %q", response.StatusCode, body)
	}
	if response.Header.Get("Cache-Control") == "" || !strings.Contains(response.Header.Get("Cache-Control"), "public") {
		t.Fatalf("Cache-Control = %q, want a public cache lifetime", response.Header.Get("Cache-Control"))
	}
	if got := origin.hitCount("/files/abc"); got != 1 {
		t.Fatalf("origin hits after first GET = %d, want 1", got)
	}

	_, body = getBody(t, front.URL+"/files/abc", nil)
	if body != "hello world" {
		t.Fatalf("second GET body = %q", body)
	}
	if got := origin.hitCount("/files/abc"); got != 1 {
		t.Fatalf("origin hits after second GET = %d, want the cached copy", got)
	}

	snapshot := server.stats.Snapshot()
	if snapshot.FileStored != 1 || snapshot.FileHits < 1 {
		t.Fatalf("stats = %+v, want one store and at least one hit", snapshot)
	}
}

func TestFileServerRevalidatesWithETag(t *testing.T) {
	origin := newCountingOrigin()
	origin.bodies["/files/abc"] = "hello world"
	_, front := newFilesTestServer(t, origin, "https://cdn.example", nil)

	response, _ := getBody(t, front.URL+"/files/abc", nil)
	etag := response.Header.Get("ETag")
	if etag == "" {
		t.Fatal("first GET must carry an ETag")
	}
	conditional, body := getBody(t, front.URL+"/files/abc", map[string]string{"If-None-Match": etag})
	if conditional.StatusCode != http.StatusNotModified {
		t.Fatalf("conditional GET = %d %q, want 304", conditional.StatusCode, body)
	}
}

func TestFileServerServesRangesFromCache(t *testing.T) {
	origin := newCountingOrigin()
	origin.bodies["/files/abc"] = "hello world"
	_, front := newFilesTestServer(t, origin, "https://cdn.example", nil)

	_, _ = getBody(t, front.URL+"/files/abc", nil)
	response, body := getBody(t, front.URL+"/files/abc", map[string]string{"Range": "bytes=0-1"})
	if response.StatusCode != http.StatusPartialContent || body != "he" {
		t.Fatalf("range GET = %d %q, want 206 and two bytes", response.StatusCode, body)
	}
	if got := origin.hitCount("/files/abc"); got != 1 {
		t.Fatalf("origin hits = %d, want the range served from cache", got)
	}
}

func TestFileServerRejectsPathsOutsideFiles(t *testing.T) {
	origin := newCountingOrigin()
	_, front := newFilesTestServer(t, origin, "https://cdn.example", nil)

	for _, path := range []string{"/other/abc", "/files/", "/files/a/b", "/files/../abc"} {
		response, _ := getBody(t, front.URL+path, nil)
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", path, response.StatusCode)
		}
	}
}

func TestFileServerStripsPublicPrefix(t *testing.T) {
	origin := newCountingOrigin()
	origin.bodies["/files/abc"] = "hello world"
	_, front := newFilesTestServer(t, origin, "https://cdn.example/cdn", nil)

	response, body := getBody(t, front.URL+"/cdn/files/abc", nil)
	if response.StatusCode != http.StatusOK || body != "hello world" {
		t.Fatalf("prefixed GET = %d %q", response.StatusCode, body)
	}
	missing, _ := getBody(t, front.URL+"/files/abc", nil)
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("unprefixed GET = %d, want 404", missing.StatusCode)
	}
}

func TestFileServerEvictsOldestEntry(t *testing.T) {
	origin := newCountingOrigin()
	origin.bodies["/files/one"] = "0123456789"
	origin.bodies["/files/two"] = "abcdefghij"
	_, front := newFilesTestServer(t, origin, "https://cdn.example", func(files *FilesConfig) {
		files.CacheMaxBytes = 10
		files.MaxObjectBytes = 10
	})

	_, _ = getBody(t, front.URL+"/files/one", nil)
	_, _ = getBody(t, front.URL+"/files/two", nil)
	_, _ = getBody(t, front.URL+"/files/one", nil)

	if got := origin.hitCount("/files/one"); got != 2 {
		t.Fatalf("origin hits for the evicted entry = %d, want 2", got)
	}
	if got := origin.hitCount("/files/two"); got != 1 {
		t.Fatalf("origin hits for the retained entry = %d, want 1", got)
	}
}

func TestFileServerServesHeadFromCache(t *testing.T) {
	origin := newCountingOrigin()
	origin.bodies["/files/abc"] = "hello world"
	_, front := newFilesTestServer(t, origin, "https://cdn.example", nil)

	_, _ = getBody(t, front.URL+"/files/abc", nil)
	request, _ := http.NewRequest(http.MethodHead, front.URL+"/files/abc", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("HEAD: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("HEAD status = %d", response.StatusCode)
	}
	if got := origin.hitCount("/files/abc"); got != 1 {
		t.Fatalf("origin hits = %d, want HEAD served from cache", got)
	}
}

func TestFileServerRejectsNonFileMethods(t *testing.T) {
	origin := newCountingOrigin()
	_, front := newFilesTestServer(t, origin, "https://cdn.example", nil)

	request, _ := http.NewRequest(http.MethodPost, front.URL+"/files/abc", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", response.StatusCode)
	}

	options, err := http.NewRequest(http.MethodOptions, front.URL+"/files/abc", nil)
	if err != nil {
		t.Fatalf("OPTIONS request: %v", err)
	}
	response, err = http.DefaultClient.Do(options)
	if err != nil {
		t.Fatalf("OPTIONS: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d, want 204", response.StatusCode)
	}
	if response.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("OPTIONS CORS = %q", response.Header.Get("Access-Control-Allow-Origin"))
	}
}
