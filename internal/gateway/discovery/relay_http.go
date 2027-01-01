package discovery

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"net/url"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/gateway/logging"
)

// maxRelayRegistrationBody bounds a registration payload.
const maxRelayRegistrationBody = 4 << 10

// RelayAPI is the relay control plane.
//
// Relays are deployed outside the cluster network, so they cannot reach the
// internal gRPC discovery service and the elected checker cannot dial them.
// They register, renew, and report their own health over the gateway's public
// HTTPS entry instead, which needs no new port and no public gRPC listener.
type RelayAPI struct {
	registry *Registry
	service  string
	token    string
	lease    time.Duration
}

func NewRelayAPI(registry *Registry, service, token string, lease time.Duration) *RelayAPI {
	return &RelayAPI{
		registry: registry,
		service:  service,
		token:    strings.TrimSpace(token),
		lease:    lease,
	}
}

// RegisterRoutes mounts the control endpoints on r.
//
// Mount it on a router without the readiness gate: a relay must be able to
// register and renew while the core fleet is unhealthy, which is exactly when
// the catalog has to stay accurate.
func (a *RelayAPI) RegisterRoutes(r gin.IRouter) {
	r.PUT("/relays/:id", a.upsert)
	r.DELETE("/relays/:id", a.deregister)
}

// relayRegistration is the self-reported state of one relay node.
type relayRegistration struct {
	Endpoint   string                  `json:"endpoint"`
	Port       int                     `json:"port"`
	Region     string                  `json:"region"`
	Weight     int32                   `json:"weight"`
	Healthy    bool                    `json:"healthy"`
	APIEnabled *bool                   `json:"api_enabled,omitempty"`
	Files      *relayFilesRegistration `json:"files,omitempty"`
	Metrics    *relayMetrics           `json:"metrics,omitempty"`
}

// relayFilesRegistration is the optional HTTP file cache a relay advertises.
type relayFilesRegistration struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	Healthy bool   `json:"healthy"`
	// Proxy reports that this file endpoint also serves signed third-party
	// images; the catalog exposes it as files.proxy.
	Proxy bool `json:"proxy,omitempty"`
}

// relayMetrics is the optional operational snapshot a relay reports on its
// heartbeat. It is kept as metadata so the catalog can expose it without a
// second control path.
type relayMetrics struct {
	UptimeSeconds     int64 `json:"uptime_seconds"`
	Active            int64 `json:"active"`
	Accepted          int64 `json:"accepted"`
	Rejected          int64 `json:"rejected"`
	DialErrors        int64 `json:"dial_errors"`
	SNIRejects        int64 `json:"sni_rejects"`
	BytesUp           int64 `json:"bytes_up"`
	FileHits          int64 `json:"file_hits"`
	FileMisses        int64 `json:"file_misses"`
	FileStored        int64 `json:"file_stored"`
	FileBytes         int64 `json:"file_bytes"`
	FileErrors        int64 `json:"file_errors"`
	BytesDown         int64 `json:"bytes_down"`
	FileCacheBytes    int64 `json:"file_cache_bytes"`
	FileCacheEntries  int64 `json:"file_cache_entries"`
	FileCacheMaxBytes int64 `json:"file_cache_max_bytes"`
	ProxyHits         int64 `json:"proxy_hits"`
	ProxyMisses       int64 `json:"proxy_misses"`
	ProxyStored       int64 `json:"proxy_stored"`
	ProxyBytes        int64 `json:"proxy_bytes"`
	ProxyErrors       int64 `json:"proxy_errors"`
	ProxyRejects      int64 `json:"proxy_rejects"`
}

// upsert registers a relay or renews its lease, carrying the relay's own health
// report. It is idempotent so a relay can recover from a gateway restart by
// re-registering on its next heartbeat.
func (a *RelayAPI) upsert(c *gin.Context) {
	if !a.authorize(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		httpx.BadRequest(c, "BAD_REQUEST", "relay id is required")
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRelayRegistrationBody)
	var body relayRegistration
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "BAD_REQUEST", "invalid relay registration payload")
		return
	}

	apiEnabled := body.APIEnabled == nil || *body.APIEnabled
	if apiEnabled {
		host := strings.TrimSpace(body.Endpoint)
		if host == "" {
			httpx.BadRequest(c, "BAD_REQUEST", "relay endpoint is required")
			return
		}
		if body.Port < 1 || body.Port > 65535 {
			httpx.BadRequest(c, "BAD_REQUEST", "relay port must be between 1 and 65535")
			return
		}
	} else if body.Files == nil || !body.Files.Enabled {
		httpx.BadRequest(c, "BAD_REQUEST", "a file-only relay must enable files")
		return
	}
	weight := body.Weight
	if weight < 1 {
		weight = 1
	}

	instance := &gen.DyServiceInstance{
		Service:    a.service,
		InstanceId: id,
		Weight:     weight,
	}
	if apiEnabled {
		instance.Endpoints = map[string]string{
			"tcp": net.JoinHostPort(strings.TrimSpace(body.Endpoint), strconv.Itoa(body.Port)),
		}
	}
	metadata := make(map[string]string, 6)
	metadata[metadataAPIEnabled] = strconv.FormatBool(apiEnabled)
	if region := strings.ToLower(strings.TrimSpace(body.Region)); region != "" {
		metadata[metadataRegion] = region
	}
	if body.Files != nil && body.Files.Enabled {
		baseURL, ok := normalizeRelayFilesBaseURL(body.Files.BaseURL)
		if !ok {
			httpx.BadRequest(c, "BAD_REQUEST", "relay files base_url must be an absolute http(s) URL without a query or fragment")
			return
		}
		if instance.Endpoints == nil {
			instance.Endpoints = make(map[string]string, 1)
		}
		instance.Endpoints["files"] = baseURL
		metadata[metadataFilesEnabled] = "true"
		metadata[metadataFilesBaseURL] = baseURL
		metadata[metadataFilesHealthy] = strconv.FormatBool(body.Files.Healthy)
		metadata[metadataFilesProxy] = strconv.FormatBool(body.Files.Proxy)
	}
	if body.Metrics != nil {
		encoded, err := json.Marshal(body.Metrics)
		if err != nil {
			httpx.BadRequest(c, "BAD_REQUEST", "invalid relay metrics")
			return
		}
		metadata[metadataMetrics] = string(encoded)
	}
	if len(metadata) > 0 {
		instance.Metadata = metadata
	}

	_, expiresAt, err := a.registry.RegisterSelfReported(
		c.Request.Context(),
		instance,
		a.lease,
		body.Healthy,
	)
	if err != nil {
		logging.Log.Warn("Relay registration failed", "error", err, "relay", id)
		httpx.Fail(c, errs.New("BAD_GATEWAY", "unable to register relay", http.StatusBadGateway))
		return
	}

	logging.Log.Info("Relay registered", "relay", id, "tcp", instance.GetEndpoints()["tcp"], "region", instance.GetMetadata()["region"], "healthy", body.Healthy, "expiresAt", expiresAt)
	c.JSON(http.StatusOK, gin.H{
		"id":                       id,
		"lease_expires_at_unix_ms": expiresAt.UnixMilli(),
	})
}

// deregister withdraws a relay so it leaves the catalog before its lease ends.
func (a *RelayAPI) deregister(c *gin.Context) {
	if !a.authorize(c) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		httpx.BadRequest(c, "BAD_REQUEST", "relay id is required")
		return
	}

	if err := a.registry.Deregister(c.Request.Context(), a.service, id); err != nil {
		logging.Log.Warn("Relay deregistration failed", "error", err, "relay", id)
		httpx.Fail(c, errs.New("BAD_GATEWAY", "unable to deregister relay", http.StatusBadGateway))
		return
	}

	logging.Log.Info("Relay deregistered", "relay", id)
	c.Status(http.StatusNoContent)
}

func (a *RelayAPI) authorize(c *gin.Context) bool {
	if a.token == "" {
		httpx.Fail(c, errs.New("SERVICE_UNAVAILABLE", "relay registration is not configured", http.StatusServiceUnavailable))
		return false
	}
	if !BearerMatches(c.GetHeader("Authorization"), a.token) {
		c.Header("WWW-Authenticate", "Bearer")
		httpx.Fail(c, errs.New("UNAUTHORIZED", "invalid relay credential", http.StatusUnauthorized))
		return false
	}
	return true
}

// normalizeRelayFilesBaseURL accepts an absolute http(s) URL with no query or
// fragment and returns it without a trailing slash.
func normalizeRelayFilesBaseURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	return strings.TrimRight(trimmed, "/"), true
}
