package relay

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"srv.solsynth.dev/sosys/blade/logging"
)

const (
	// proxyUserAgent identifies the relay to third-party image hosts. Proxy
	// fetches never forward the client's User-Agent, cookies or referrer.
	proxyUserAgent = "blade-relay"
	// maxProxyRedirects bounds an upstream redirect chain.
	maxProxyRedirects = 3
	// proxySniffBytes is how much of an object http.DetectContentType inspects.
	proxySniffBytes = 512
)

// errProxyBlockedAddress marks a target that resolves to a non-public address.
var errProxyBlockedAddress = errors.New("relay: proxy target address is not public")

// proxySelfHosts lists the hosts this relay answers on, so a signed URL that
// points back at the relay itself is refused instead of looping.
func proxySelfHosts(cfg RelayConfig, publicBase *url.URL) []string {
	hosts := make([]string, 0, 2)
	add := func(raw string) {
		host := strings.TrimSpace(raw)
		if split, _, err := net.SplitHostPort(host); err == nil {
			host = split
		}
		host = strings.ToLower(strings.TrimRight(host, "."))
		if host == "" {
			return
		}
		for _, existing := range hosts {
			if existing == host {
				return
			}
		}
		hosts = append(hosts, host)
	}
	if publicBase != nil {
		add(publicBase.Hostname())
	}
	add(cfg.PublicHost)
	return hosts
}

// isSelfProxyTarget reports whether canonical points at this relay.
func (f *FileServer) isSelfProxyTarget(canonical string) bool {
	parsed, err := url.Parse(canonical)
	if err != nil {
		return true
	}
	host := strings.ToLower(parsed.Hostname())
	for _, self := range f.selfHosts {
		if host == self {
			return true
		}
	}
	return false
}

// handleProxy serves one HMAC-signed third-party image. The path carries two
// segments, the signature and the base64url target; the request's own query
// string is ignored so a cache key cannot be split by a caller.
func (f *FileServer) handleProxy(w http.ResponseWriter, r *http.Request, requestPath string) {
	if len(requestPath) > maxProxyRequestPathBytes {
		f.rejectProxy(w, http.StatusBadRequest, "signed path is too long")
		return
	}
	segments := strings.Split(strings.TrimPrefix(requestPath, proxyPathPrefix), "/")
	if len(segments) != 2 || segments[0] == "" || segments[1] == "" {
		f.rejectProxy(w, http.StatusBadRequest, "malformed proxy path")
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(segments[1])
	if err != nil || len(raw) == 0 {
		f.rejectProxy(w, http.StatusBadRequest, "malformed proxy target")
		return
	}
	canonical, ok := CanonicalProxyTarget(string(raw))
	if !ok {
		f.rejectProxy(w, http.StatusForbidden, "proxy target is not allowed")
		return
	}
	if !verifyProxySignature(f.proxyKey, canonical, segments[0]) {
		f.rejectProxy(w, http.StatusForbidden, "invalid proxy signature")
		return
	}
	if f.isSelfProxyTarget(canonical) {
		f.rejectProxy(w, http.StatusForbidden, "proxy target is this relay")
		return
	}

	setProxyResponseHeaders(w)
	key := "proxy:" + canonical
	if r.Method == http.MethodHead {
		f.serveProxyHead(w, r, canonical, key)
		return
	}
	f.serveProxyGet(w, r, canonical, key)
}

// rejectProxy counts and answers a request the signature or the shape rules
// refused. Nothing about it is cacheable.
func (f *FileServer) rejectProxy(w http.ResponseWriter, status int, message string) {
	f.stats.ProxyRejects.Add(1)
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, message, status)
}

// setProxyResponseHeaders hardens every proxy response, on hits and misses
// alike: the body is an image the relay never renders, so it may not be
// sniffed, framed, or treated as same-origin.
func setProxyResponseHeaders(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Access-Control-Allow-Origin", "*")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Cross-Origin-Resource-Policy", "cross-origin")
	header.Set("Referrer-Policy", "no-referrer")
}

func (f *FileServer) serveProxyGet(w http.ResponseWriter, r *http.Request, canonical, key string) {
	now := time.Now()
	if entry, ok := f.cache.get(key); ok && now.Before(entry.ExpiresAt) {
		f.stats.ProxyHits.Add(1)
		if f.serveEntry(w, r, entry) {
			return
		}
		f.cache.delete(key)
	}

	f.stats.ProxyMisses.Add(1)
	unlock := f.flights.lock(key)
	defer unlock()

	now = time.Now()
	entry, hasEntry := f.cache.get(key)
	if hasEntry && !f.cache.hasData(key) {
		f.cache.delete(key)
		hasEntry = false
	}
	if hasEntry && now.Before(entry.ExpiresAt) {
		f.stats.ProxyHits.Add(1)
		if f.serveEntry(w, r, entry) {
			return
		}
		f.cache.delete(key)
		hasEntry = false
	}

	// A cache hit never takes a slot: only an actual upstream fetch does.
	select {
	case f.proxySem <- struct{}{}:
		defer func() { <-f.proxySem }()
	default:
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "too many upstream fetches", http.StatusServiceUnavailable)
		return
	}

	f.fetchProxyAndServe(w, r, canonical, key, entry, hasEntry)
}

func (f *FileServer) fetchProxyAndServe(w http.ResponseWriter, r *http.Request, canonical, key string, stale cacheMetadata, hasStale bool) {
	ctx, cancel := context.WithTimeout(r.Context(), f.cfg.Relay.Files.RequestTimeout)
	defer cancel()

	response, err := f.fetchProxyObject(ctx, http.MethodGet, canonical)
	if err != nil {
		if errors.Is(err, errProxyBlockedAddress) {
			f.rejectProxy(w, http.StatusForbidden, "proxy target resolves to a non-public address")
			return
		}
		f.stats.ProxyErrors.Add(1)
		if hasStale && f.serveStale(w, r, stale) {
			return
		}
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()

	switch {
	case response.StatusCode == http.StatusOK:
		f.storeProxyObject(w, r, response, key, stale, hasStale)
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusForbidden:
		f.cache.delete(key)
		w.WriteHeader(response.StatusCode)
	case response.StatusCode >= http.StatusInternalServerError:
		f.stats.ProxyErrors.Add(1)
		if hasStale && f.serveStale(w, r, stale) {
			return
		}
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	default:
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream responded with an unusable status", http.StatusBadGateway)
	}
}

// storeProxyObject buffers one upstream image into a temporary cache file,
// validates it, and only then commits or streams it. Nothing is written to the
// client before the object is known to be a bounded image, and no temporary
// file survives any error path.
func (f *FileServer) storeProxyObject(w http.ResponseWriter, r *http.Request, response *http.Response, key string, stale cacheMetadata, hasStale bool) {
	limit := f.cfg.Relay.Files.Proxy.MaxObjectBytes
	if encoding := strings.TrimSpace(response.Header.Get("Content-Encoding")); encoding != "" && !strings.EqualFold(encoding, "identity") {
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream response is encoded", http.StatusBadGateway)
		return
	}
	if response.ContentLength > limit {
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream object is too large", http.StatusRequestEntityTooLarge)
		return
	}

	temp, tempPath, err := f.cache.createTemp(key)
	if err != nil {
		f.stats.ProxyErrors.Add(1)
		if hasStale && f.serveStale(w, r, stale) {
			return
		}
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	written, copyErr := io.Copy(temp, io.LimitReader(response.Body, limit+1))
	closeErr := temp.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tempPath)
		f.stats.ProxyErrors.Add(1)
		if hasStale && f.serveStale(w, r, stale) {
			return
		}
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	if written > limit {
		_ = os.Remove(tempPath)
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream object is too large", http.StatusRequestEntityTooLarge)
		return
	}
	if written == 0 {
		_ = os.Remove(tempPath)
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream object is empty", http.StatusBadGateway)
		return
	}

	sniffed, err := readTempHead(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	contentType, ok := proxyContentType(response.Header.Get("Content-Type"), sniffed)
	if !ok {
		_ = os.Remove(tempPath)
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream object is not an image", http.StatusUnsupportedMediaType)
		return
	}

	now := time.Now()
	meta := cacheMetadata{
		Key:          key,
		Size:         written,
		ContentType:  contentType,
		OriginETag:   response.Header.Get("ETag"),
		LastModified: response.Header.Get("Last-Modified"),
		StoredAt:     now,
		ExpiresAt:    f.expiresAt(response.Header, now),
		LastAccess:   now,
	}
	meta.ETag = meta.OriginETag
	if meta.ETag == "" {
		meta.ETag = `W/"` + keyDigest(key) + `"`
	}

	if !proxyCacheableResponse(response.Header) {
		f.serveProxyTemp(w, r, tempPath, meta)
		return
	}
	if err := f.cache.put(key, meta, tempPath); err != nil {
		logging.Log.Debug().Err(err).Str("key", key).Msg("Relay proxy cache store failed")
		f.stats.ProxyErrors.Add(1)
		if hasStale && f.serveStale(w, r, stale) {
			return
		}
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	f.stats.ProxyStored.Add(1)
	f.stats.ProxyBytes.Add(written)
	if !f.serveEntry(w, r, meta) {
		f.cache.delete(key)
		http.Error(w, "cache entry unavailable", http.StatusBadGateway)
	}
}

// serveProxyTemp answers one uncacheable object from its temporary file and
// removes that file when the response is done.
func (f *FileServer) serveProxyTemp(w http.ResponseWriter, r *http.Request, tempPath string, meta cacheMetadata) {
	defer func() { _ = os.Remove(tempPath) }()

	file, err := os.Open(tempPath)
	if err != nil {
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer file.Close()

	setProxyEntryHeaders(w, meta)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", meta.StoredAt, file)
}

// serveProxyHead reports an image's metadata without caching a body.
func (f *FileServer) serveProxyHead(w http.ResponseWriter, r *http.Request, canonical, key string) {
	if entry, ok := f.cache.get(key); ok && time.Now().Before(entry.ExpiresAt) {
		f.stats.ProxyHits.Add(1)
		setProxyEntryHeaders(w, entry)
		w.Header().Set("Content-Length", strconv.FormatInt(entry.Size, 10))
		w.Header().Set("Cache-Control", cacheControl(entry, time.Now()))
		w.WriteHeader(http.StatusOK)
		return
	}

	f.stats.ProxyMisses.Add(1)
	ctx, cancel := context.WithTimeout(r.Context(), f.cfg.Relay.Files.RequestTimeout)
	defer cancel()
	select {
	case f.proxySem <- struct{}{}:
		defer func() { <-f.proxySem }()
	case <-ctx.Done():
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "too many upstream fetches", http.StatusServiceUnavailable)
		return
	}

	response, err := f.fetchProxyObject(ctx, http.MethodHead, canonical)
	if err != nil {
		if errors.Is(err, errProxyBlockedAddress) {
			f.rejectProxy(w, http.StatusForbidden, "proxy target resolves to a non-public address")
			return
		}
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()

	switch {
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusForbidden:
		w.WriteHeader(response.StatusCode)
		return
	case response.StatusCode != http.StatusOK:
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}

	limit := f.cfg.Relay.Files.Proxy.MaxObjectBytes
	if response.ContentLength > limit {
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream object is too large", http.StatusRequestEntityTooLarge)
		return
	}
	declared := strings.TrimSpace(response.Header.Get("Content-Type"))
	mediaType, _, err := mime.ParseMediaType(declared)
	if declared == "" || err != nil || !strings.HasPrefix(mediaType, "image/") {
		f.stats.ProxyErrors.Add(1)
		http.Error(w, "upstream object is not an image", http.StatusUnsupportedMediaType)
		return
	}

	w.Header().Set("Content-Type", mediaType)
	if response.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(response.ContentLength, 10))
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

// setProxyEntryHeaders writes the cache metadata a proxy response carries.
func setProxyEntryHeaders(w http.ResponseWriter, meta cacheMetadata) {
	if meta.ContentType != "" {
		w.Header().Set("Content-Type", meta.ContentType)
	}
	if meta.ETag != "" {
		w.Header().Set("ETag", meta.ETag)
	}
	modified := meta.LastModified
	if modified == "" && !meta.StoredAt.IsZero() {
		modified = meta.StoredAt.UTC().Format(http.TimeFormat)
	}
	if modified != "" {
		w.Header().Set("Last-Modified", modified)
	}
}

// proxyContentType accepts an image only when the declared type and the sniffed
// bytes agree. A declared image/* with an octet-stream sniff covers AVIF and
// HEIC, whose containers the standard sniffer does not know.
func proxyContentType(declared string, sniffed []byte) (string, bool) {
	detected := http.DetectContentType(sniffed)
	if strings.TrimSpace(declared) == "" {
		if strings.HasPrefix(detected, "image/") {
			return detected, true
		}
		return "", false
	}
	mediaType, _, err := mime.ParseMediaType(declared)
	if err != nil || !strings.HasPrefix(mediaType, "image/") {
		return "", false
	}
	if strings.HasPrefix(detected, "image/") || detected == "application/octet-stream" {
		return mediaType, true
	}
	return "", false
}

// proxyCacheableResponse refuses to store an object the origin marked private
// or uncacheable, including a Vary: * that would make the key meaningless.
func proxyCacheableResponse(headers http.Header) bool {
	if headers.Get("Set-Cookie") != "" {
		return false
	}
	for _, token := range strings.Split(strings.ToLower(headers.Get("Cache-Control")), ",") {
		token = strings.TrimSpace(token)
		switch {
		case token == "no-store", token == "private", token == "no-cache",
			strings.HasPrefix(token, "no-store="), strings.HasPrefix(token, "private="),
			strings.HasPrefix(token, "no-cache="):
			return false
		}
	}
	if strings.EqualFold(strings.TrimSpace(headers.Get("Pragma")), "no-cache") {
		return false
	}
	for _, token := range strings.Split(headers.Get("Vary"), ",") {
		if strings.TrimSpace(token) == "*" {
			return false
		}
	}
	return true
}

// readTempHead reads the first sniff bytes of a buffered object.
func readTempHead(tempPath string) ([]byte, error) {
	file, err := os.Open(tempPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	head := make([]byte, proxySniffBytes)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return head[:n], nil
}

// fetchProxyObject issues one upstream request. Origin headers are fixed: no
// client credential, cookie, referrer, range or arbitrary header is forwarded,
// and the CDN origin marker is deliberately absent because this is not DysonFS.
func (f *FileServer) fetchProxyObject(ctx context.Context, method, canonical string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, canonical, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", proxyUserAgent)
	request.Header.Set("Accept", "image/*")
	request.Header.Set("Accept-Encoding", "identity")
	return f.proxyClient.Do(request)
}

// newProxyHTTPClient builds the guarded client used for every third-party
// image fetch. Environment proxies are ignored, TLS verification is always on
// and TLS 1.2 is the floor, whatever the DysonFS origin settings say: the
// target is an arbitrary public host, not the operator's own origin.
func newProxyHTTPClient(files FilesConfig) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = safeProxyDialContext(&net.Dialer{
		Timeout:   files.RequestTimeout,
		KeepAlive: 30 * time.Second,
	})
	transport.TLSHandshakeTimeout = files.RequestTimeout
	transport.ResponseHeaderTimeout = files.RequestTimeout
	transport.TLSClientConfig = &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: false,
	}
	return &http.Client{Transport: transport, CheckRedirect: checkProxyRedirect}
}

// safeProxyDialContext resolves a target once, refuses any address in a blocked
// range, and dials only a validated IP. Pinning the address means a second DNS
// answer cannot swap in a private destination between the check and the dial.
func safeProxyDialContext(dialer *net.Dialer) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(addresses) == 0 {
			return nil, errProxyBlockedAddress
		}
		for _, resolved := range addresses {
			if blockedProxyAddress(resolved.IP) {
				return nil, errProxyBlockedAddress
			}
		}
		var lastErr error
		for _, resolved := range addresses {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errProxyBlockedAddress
		}
		return nil, lastErr
	}
}

// checkProxyRedirect re-validates every hop: canonicalization (scheme, port,
// credentials, literal address) plus the https -> http downgrade refusal. The
// relaying headers are reset so a hop never learns where the client came from.
func checkProxyRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= maxProxyRedirects {
		return errors.New("relay: too many proxy redirects")
	}
	canonical, ok := CanonicalProxyTarget(request.URL.String())
	if !ok {
		return errProxyBlockedAddress
	}
	if previous := via[len(via)-1]; previous.URL.Scheme == "https" && request.URL.Scheme == "http" {
		return errors.New("relay: refusing to downgrade proxy redirect to http")
	}
	parsed, err := url.Parse(canonical)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil && blockedProxyAddress(ip) {
		return errProxyBlockedAddress
	}

	request.URL = parsed
	request.Host = parsed.Host
	request.Header.Del("Referer")
	request.Header.Set("User-Agent", proxyUserAgent)
	request.Header.Set("Accept", "image/*")
	request.Header.Set("Accept-Encoding", "identity")
	return nil
}
