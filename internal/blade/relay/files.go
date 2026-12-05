package relay

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"srv.solsynth.dev/sosys/blade/logging"
)

const (
	// CDNOriginHeader marks relay-origin requests. DysonFS must not redirect
	// those back to a CDN, or the relay would loop on itself.
	CDNOriginHeader = "X-Blade-CDN-Origin"

	cdnHealthPath   = "/health"
	cdnAlivePath    = "/alive"
	cdnFilesPrefix  = "/files/"
	maxHealthDrain  = 4 << 10
	serverName      = "blade-relay"
	fileServerReadH = 10 * time.Second
)

// FileServer is the relay's HTTP edge cache. It accepts only anonymous file
// paths under /files/<id>, fetches them from the configured origin, and serves
// repeat requests from a disk-backed LRU.
type FileServer struct {
	cfg          Config
	stats        *Stats
	origin       *url.URL
	publicPrefix string
	client       *http.Client
	cache        *diskCache
	flights      *keyedMutex
	proxyKey     []byte
	proxyClient  *http.Client
	proxySem     chan struct{}
	selfHosts    []string

	mu     sync.Mutex
	srv    *http.Server
	closed bool
}

// NewFileServer validates the files configuration and opens the disk cache.
func NewFileServer(cfg Config, stats *Stats) (*FileServer, error) {
	files := cfg.Relay.Files
	if !files.Enabled {
		return nil, fmt.Errorf("relay files are not enabled")
	}
	if err := validateFilesConfig(files); err != nil {
		return nil, err
	}
	origin, err := url.Parse(files.Origin)
	if err != nil {
		return nil, fmt.Errorf("relay.files.origin: %w", err)
	}
	if origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") {
		return nil, fmt.Errorf("relay.files.origin must be an absolute http(s) URL, got %q", files.Origin)
	}
	publicBase, err := url.Parse(files.PublicBaseURL)
	if err != nil {
		return nil, fmt.Errorf("relay.files.publicBaseUrl: %w", err)
	}
	if publicBase.Host == "" || (publicBase.Scheme != "http" && publicBase.Scheme != "https") {
		return nil, fmt.Errorf("relay.files.publicBaseUrl must be an absolute http(s) URL, got %q", files.PublicBaseURL)
	}

	prefix := strings.TrimRight(publicBase.Path, "/")
	if prefix == "/" {
		prefix = ""
	}

	cache, err := newDiskCache(files.CacheDir, files.CacheMaxBytes)
	if err != nil {
		return nil, err
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{
		Timeout:   files.RequestTimeout,
		KeepAlive: 30 * time.Second,
	}).DialContext
	transport.TLSHandshakeTimeout = files.RequestTimeout
	transport.ResponseHeaderTimeout = files.RequestTimeout
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: files.TLSSkipVerify}
	client := &http.Client{Transport: transport}

	if stats == nil {
		stats = NewStats()
	}
	server := &FileServer{
		cfg:          cfg,
		stats:        stats,
		origin:       origin,
		publicPrefix: prefix,
		client:       client,
		cache:        cache,
		flights:      newKeyedMutex(),
		selfHosts:    proxySelfHosts(cfg.Relay, publicBase),
	}
	if files.Proxy.Enabled {
		server.proxyKey = []byte(files.Proxy.SigningKey)
		server.proxySem = make(chan struct{}, files.Proxy.MaxConcurrentFetches)
		server.proxyClient = newProxyHTTPClient(files)
	}
	return server, nil
}

// Handler returns the cache handler; Serve uses it, tests call it directly.
func (f *FileServer) Handler() http.Handler {
	return http.HandlerFunc(f.handle)
}

// Serve accepts HTTP requests on ln until Shutdown is called.
func (f *FileServer) Serve(ln net.Listener) error {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return net.ErrClosed
	}
	server := &http.Server{
		Handler:           f.Handler(),
		ReadHeaderTimeout: fileServerReadH,
	}
	f.srv = server
	f.mu.Unlock()

	if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown stops accepting and waits for live requests.
func (f *FileServer) Shutdown(ctx context.Context) error {
	f.mu.Lock()
	f.closed = true
	server := f.srv
	f.mu.Unlock()
	if server == nil {
		return nil
	}
	return server.Shutdown(ctx)
}

// CacheStats reports the current cache occupancy and byte budget.
func (f *FileServer) CacheStats() (bytes int64, entries int, maxBytes int64) {
	if f == nil || f.cache == nil {
		return 0, 0, 0
	}
	bytes, entries = f.cache.stats()
	return bytes, entries, f.cfg.Relay.Files.CacheMaxBytes
}

func (f *FileServer) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Server", serverName)
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet, http.MethodHead:
	default:
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.URL.Path == cdnHealthPath || r.URL.Path == cdnAlivePath {
		w.WriteHeader(http.StatusOK)
		return
	}

	remainder, ok := f.stripDeploymentPrefix(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasPrefix(remainder, cdnFilesPrefix):
		stripped, ok := stripFilesPath(remainder)
		if !ok {
			http.NotFound(w, r)
			return
		}
		query := canonicalQuery(r.URL.Query())
		key := stripped
		if query != "" {
			key += "?" + query
		}

		if r.Method == http.MethodHead {
			f.serveHead(w, r, stripped, query, key)
			return
		}
		f.serveGet(w, r, stripped, query, key)
	case f.proxyKey != nil && strings.HasPrefix(remainder, proxyPathPrefix):
		f.handleProxy(w, r, remainder)
	default:
		http.NotFound(w, r)
	}
}

// stripDeploymentPrefix removes the deployment's public path prefix. What
// remains is either a file path or a signed proxy path; each has its own
// shape check, so one listener cannot become an open proxy for the other.
func (f *FileServer) stripDeploymentPrefix(requestPath string) (string, bool) {
	if f.publicPrefix != "" {
		if !strings.HasPrefix(requestPath, f.publicPrefix+"/") {
			return "", false
		}
		requestPath = requestPath[len(f.publicPrefix):]
	}
	return requestPath, true
}

// stripFilesPath enforces the single allowed file shape: /files/<one-segment-id>.
func stripFilesPath(requestPath string) (string, bool) {
	if cleaned := path.Clean(requestPath); cleaned != requestPath {
		return "", false
	}
	id := strings.TrimPrefix(requestPath, cdnFilesPrefix)
	if id == "" || id == "." || id == ".." || strings.Contains(id, "/") {
		return "", false
	}
	return requestPath, true
}

// canonicalQuery sorts the query and drops share tokens: the edge only caches
// anonymous public content, so a share link must not become a cached object.
func canonicalQuery(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	filtered := make(url.Values, len(values))
	for key, list := range values {
		if key == "share_token" {
			continue
		}
		filtered[key] = append([]string(nil), list...)
	}
	return filtered.Encode()
}

func (f *FileServer) serveGet(w http.ResponseWriter, r *http.Request, strippedPath, query, key string) {
	now := time.Now()
	if entry, ok := f.cache.get(key); ok && now.Before(entry.ExpiresAt) {
		f.stats.FileHits.Add(1)
		if f.serveEntry(w, r, entry) {
			return
		}
	}

	f.stats.FileMisses.Add(1)
	unlock := f.flights.lock(key)
	defer unlock()

	now = time.Now()
	entry, hasEntry := f.cache.get(key)
	if hasEntry && !f.cache.hasData(key) {
		f.cache.delete(key)
		hasEntry = false
	}
	if hasEntry && now.Before(entry.ExpiresAt) {
		f.stats.FileHits.Add(1)
		if f.serveEntry(w, r, entry) {
			return
		}
	}
	f.fetchAndServe(w, r, strippedPath, query, key, entry, hasEntry)
}

func (f *FileServer) fetchAndServe(w http.ResponseWriter, r *http.Request, strippedPath, query, key string, stale cacheMetadata, hasStale bool) {
	rangeHeader := ""
	if hasStale {
		rangeHeader = ""
	} else {
		rangeHeader = strings.TrimSpace(r.Header.Get("Range"))
	}

	response, err := f.fetch(r.Context(), http.MethodGet, strippedPath, query, rangeHeader, stale, hasStale)
	if err != nil {
		f.stats.FileErrors.Add(1)
		if hasStale && f.serveStale(w, r, stale) {
			return
		}
		http.Error(w, "origin unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()

	switch {
	case response.StatusCode == http.StatusNotModified && hasStale:
		expiresAt := f.expiresAt(response.Header, time.Now())
		if err := f.cache.refresh(key, expiresAt); err != nil && !errors.Is(err, errCacheEntryNotFound) {
			logging.Log.Debug().Err(err).Str("key", key).Msg("Relay cache refresh failed")
		}
		if refreshed, ok := f.cache.get(key); ok {
			stale = refreshed
		}
		if f.serveEntry(w, r, stale) {
			return
		}
		f.cache.delete(key)
		http.Error(w, "cache entry unavailable", http.StatusBadGateway)
	case response.StatusCode == http.StatusOK:
		f.storeOrStream(w, response, strippedPath, key)
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusForbidden:
		f.cache.delete(key)
		w.WriteHeader(response.StatusCode)
	case response.StatusCode >= http.StatusInternalServerError:
		f.stats.FileErrors.Add(1)
		if hasStale && f.serveStale(w, r, stale) {
			return
		}
		http.Error(w, "origin unavailable", http.StatusBadGateway)
	default:
		f.streamResponse(w, response)
	}
}

// fetch builds the origin request. Client credentials are never forwarded: the
// edge serves only anonymous public files. Redirects are followed because the
// filesystem answers /files/:id with a redirect to object storage.
func (f *FileServer) fetch(ctx context.Context, method, strippedPath, query, rangeHeader string, stale cacheMetadata, conditional bool) (*http.Response, error) {
	target := *f.origin
	target.Path = joinURLPath(f.origin.Path, strippedPath)
	target.RawQuery = query

	request, err := http.NewRequestWithContext(context.WithoutCancel(ctx), method, target.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set(CDNOriginHeader, "1")
	request.Header.Set("Accept-Encoding", "identity")
	if rangeHeader != "" {
		request.Header.Set("Range", rangeHeader)
	}
	if conditional {
		if stale.OriginETag != "" {
			request.Header.Set("If-None-Match", stale.OriginETag)
		}
		if stale.LastModified != "" {
			request.Header.Set("If-Modified-Since", stale.LastModified)
		}
	}
	return f.client.Do(request)
}

// storeOrStream streams a cacheable 200 to the client while writing the same
// bytes to a temporary cache file. The entry becomes visible only after the
// origin body ends, so readers never see a partial object.
func (f *FileServer) storeOrStream(w http.ResponseWriter, response *http.Response, strippedPath, key string) {
	if !cacheableResponse(response.Header) {
		f.cache.delete(key)
		f.streamResponse(w, response)
		return
	}

	limit := f.cfg.Relay.Files.MaxObjectBytes
	if response.ContentLength > limit {
		f.cache.delete(key)
		f.streamResponse(w, response)
		return
	}

	temp, tempPath, err := f.cache.createTemp(key)
	if err != nil {
		f.stats.FileErrors.Add(1)
		f.streamResponse(w, response)
		return
	}

	now := time.Now()
	f.copyStreamHeaders(w, response.Header)
	f.setStreamCacheHeaders(w, response.Header, strippedPath, key, now)
	w.WriteHeader(response.StatusCode)
	flushResponse(w)

	stream := &cacheStreamWriter{
		client:   w,
		cache:    temp,
		limit:    limit,
		cacheOK:  true,
		clientOK: true,
	}
	copyErr := stream.copyFrom(response.Body)
	closeErr := temp.Close()
	if copyErr != nil || closeErr != nil || stream.cacheErr != nil || !stream.cacheOK {
		_ = os.Remove(tempPath)
		if copyErr != nil || closeErr != nil || stream.cacheErr != nil {
			f.stats.FileErrors.Add(1)
		}
		return
	}

	meta := cacheMetadata{
		Key:                key,
		Size:               stream.written,
		ContentType:        response.Header.Get("Content-Type"),
		ContentEncoding:    response.Header.Get("Content-Encoding"),
		ContentDisposition: response.Header.Get("Content-Disposition"),
		OriginETag:         response.Header.Get("ETag"),
		LastModified:       response.Header.Get("Last-Modified"),
		StoredAt:           now,
		ExpiresAt:          f.expiresAt(response.Header, now),
		LastAccess:         now,
	}
	if meta.ContentType == "" {
		meta.ContentType = contentTypeFor(strippedPath)
	}
	meta.ETag = response.Header.Get("ETag")
	if meta.ETag == "" {
		meta.ETag = `W/"` + keyDigest(key) + `"`
	}

	if err := f.cache.put(key, meta, tempPath); err != nil {
		logging.Log.Debug().Err(err).Str("key", key).Msg("Relay cache store failed")
		f.stats.FileErrors.Add(1)
		return
	}
	f.stats.FileStored.Add(1)
	f.stats.FileBytes.Add(stream.written)
}

// setStreamCacheHeaders gives the first response the same cache metadata a
// later cache hit would carry.
func (f *FileServer) setStreamCacheHeaders(w http.ResponseWriter, headers http.Header, strippedPath, key string, now time.Time) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", contentTypeFor(strippedPath))
	}
	if w.Header().Get("ETag") == "" {
		w.Header().Set("ETag", `W/"`+keyDigest(key)+`"`)
	}
	if w.Header().Get("Last-Modified") == "" {
		w.Header().Set("Last-Modified", now.UTC().Format(http.TimeFormat))
	}
	remaining := int(f.expiresAt(headers, now).Sub(now).Seconds())
	if remaining < 0 {
		remaining = 0
	}
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", remaining))
}

// cacheStreamWriter tees an origin body to the cache and the client. Cache
// failures or an oversized object stop caching but never abort the client; a
// client failure stops client writes but keeps filling the cache.
type cacheStreamWriter struct {
	client   http.ResponseWriter
	cache    io.Writer
	limit    int64
	written  int64
	cacheOK  bool
	clientOK bool
	cacheErr error
}

func (w *cacheStreamWriter) copyFrom(body io.Reader) error {
	_, err := io.Copy(w, body)
	return err
}

func (w *cacheStreamWriter) Write(p []byte) (int, error) {
	if w.cacheOK {
		if w.written+int64(len(p)) > w.limit {
			w.cacheOK = false
		} else {
			n, err := w.cache.Write(p)
			if err == nil && n != len(p) {
				err = io.ErrShortWrite
			}
			if err != nil {
				w.cacheErr = err
				w.cacheOK = false
			} else {
				w.written += int64(n)
			}
		}
	}

	if w.clientOK {
		n, err := w.client.Write(p)
		if err == nil && n != len(p) {
			err = io.ErrShortWrite
		}
		if err != nil {
			w.clientOK = false
		} else if flusher, ok := w.client.(http.Flusher); ok {
			flusher.Flush()
		}
	}

	if w.cacheOK || w.clientOK {
		return len(p), nil
	}
	if w.cacheErr != nil {
		return 0, w.cacheErr
	}
	return 0, io.ErrClosedPipe
}

// flushResponse sends the response headers and any buffered body bytes.
func flushResponse(w http.ResponseWriter) {
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

// streamResponse copies the origin's status, cache headers and body without
// storing anything.
func (f *FileServer) streamResponse(w http.ResponseWriter, response *http.Response) {
	f.copyStreamHeaders(w, response.Header)
	w.WriteHeader(response.StatusCode)
	flushResponse(w)
	_, _ = io.Copy(w, response.Body)
}

var streamedResponseHeaders = []string{
	"Content-Type",
	"Content-Encoding",
	"Content-Disposition",
	"Content-Length",
	"Content-Range",
	"Accept-Ranges",
	"ETag",
	"Last-Modified",
	"Cache-Control",
	"Vary",
}

func (f *FileServer) copyStreamHeaders(w http.ResponseWriter, headers http.Header) {
	for _, name := range streamedResponseHeaders {
		if value := headers.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
}

func (f *FileServer) serveHead(w http.ResponseWriter, r *http.Request, strippedPath, query, key string) {
	if entry, ok := f.cache.get(key); ok && time.Now().Before(entry.ExpiresAt) {
		f.stats.FileHits.Add(1)
		f.setEntryHeaders(w, entry)
		w.Header().Set("Content-Length", strconv.FormatInt(entry.Size, 10))
		w.Header().Set("Cache-Control", cacheControl(entry, time.Now()))
		w.WriteHeader(http.StatusOK)
		return
	}

	f.stats.FileMisses.Add(1)
	response, err := f.fetch(r.Context(), http.MethodHead, strippedPath, query, "", cacheMetadata{}, false)
	if err != nil {
		f.stats.FileErrors.Add(1)
		http.Error(w, "origin unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusInternalServerError {
		f.stats.FileErrors.Add(1)
		http.Error(w, "origin unavailable", http.StatusBadGateway)
		return
	}
	f.copyStreamHeaders(w, response.Header)
	w.WriteHeader(response.StatusCode)
}

// serveEntry writes a cached object, letting ServeContent handle ranges,
// conditional requests and 304s. It reports false when the data file vanished.
func (f *FileServer) serveEntry(w http.ResponseWriter, r *http.Request, entry cacheMetadata) bool {
	file, err := os.Open(f.cache.dataPath(entry.Key))
	if err != nil {
		return false
	}
	defer file.Close()

	f.setEntryHeaders(w, entry)
	w.Header().Set("Cache-Control", cacheControl(entry, time.Now()))
	modTime := entry.StoredAt
	if entry.LastModified != "" {
		if parsed, err := http.ParseTime(entry.LastModified); err == nil {
			modTime = parsed
		}
	}
	http.ServeContent(w, r, "", modTime, file)
	return true
}

// serveStale delivers a stale entry with a Warning header when the origin is
// unreachable or failing.
func (f *FileServer) serveStale(w http.ResponseWriter, r *http.Request, entry cacheMetadata) bool {
	w.Header().Set("Warning", `110 - "Response is stale"`)
	return f.serveEntry(w, r, entry)
}

func (f *FileServer) setEntryHeaders(w http.ResponseWriter, entry cacheMetadata) {
	if entry.ContentType != "" {
		w.Header().Set("Content-Type", entry.ContentType)
	}
	if entry.ContentEncoding != "" {
		w.Header().Set("Content-Encoding", entry.ContentEncoding)
	}
	if entry.ContentDisposition != "" {
		w.Header().Set("Content-Disposition", entry.ContentDisposition)
	}
	if entry.ETag != "" {
		w.Header().Set("ETag", entry.ETag)
	}
	modified := entry.LastModified
	if modified == "" && !entry.StoredAt.IsZero() {
		modified = entry.StoredAt.UTC().Format(http.TimeFormat)
	}
	if modified != "" {
		w.Header().Set("Last-Modified", modified)
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
}

func cacheControl(entry cacheMetadata, now time.Time) string {
	remaining := int(entry.ExpiresAt.Sub(now).Seconds())
	if remaining < 0 {
		remaining = 0
	}
	return fmt.Sprintf("public, max-age=%d", remaining)
}

// expiresAt applies min(cacheTtl, Cache-Control max-age) to one response.
func (f *FileServer) expiresAt(headers http.Header, now time.Time) time.Time {
	ttl := f.cfg.Relay.Files.CacheTTL
	if maxAge, ok := cacheMaxAge(headers.Get("Cache-Control")); ok && maxAge < ttl {
		ttl = maxAge
	}
	if ttl <= 0 {
		ttl = time.Second
	}
	return now.Add(ttl)
}

func cacheableResponse(headers http.Header) bool {
	if headers.Get("Set-Cookie") != "" {
		return false
	}
	for _, token := range strings.Split(strings.ToLower(headers.Get("Cache-Control")), ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if token == "no-store" || token == "private" ||
			strings.HasPrefix(token, "no-store=") || strings.HasPrefix(token, "private=") {
			return false
		}
	}
	return true
}

func cacheMaxAge(cacheControl string) (time.Duration, bool) {
	for _, token := range strings.Split(strings.ToLower(cacheControl), ",") {
		token = strings.TrimSpace(token)
		if !strings.HasPrefix(token, "max-age=") {
			continue
		}
		value := strings.Trim(strings.TrimSpace(strings.TrimPrefix(token, "max-age=")), `"`)
		seconds, err := strconv.Atoi(value)
		if err != nil || seconds < 0 {
			return 0, false
		}
		return time.Duration(seconds) * time.Second, true
	}
	return 0, false
}

func contentTypeFor(requestPath string) string {
	if extension := path.Ext(requestPath); extension != "" {
		if value := mime.TypeByExtension(extension); value != "" {
			return value
		}
	}
	return "application/octet-stream"
}

func joinURLPath(base, suffix string) string {
	if base == "" || base == "/" {
		return "/" + strings.TrimLeft(suffix, "/")
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(suffix, "/")
}

// keyedMutex serializes cache fills per key without allocating a permanent
// mutex for every possible object.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyedLock
}

type keyedLock struct {
	mu   sync.Mutex
	refs int
}

func newKeyedMutex() *keyedMutex {
	return &keyedMutex{locks: make(map[string]*keyedLock)}
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	entry := k.locks[key]
	if entry == nil {
		entry = &keyedLock{}
		k.locks[key] = entry
	}
	entry.refs++
	k.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		k.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}
