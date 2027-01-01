package discovery

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

const relayTestToken = "relay-secret"

// relayInstance builds the minimal instance record the relay API publishes.
func relayInstance(service, id, tcpEndpoint string) *gen.DyServiceInstance {
	return &gen.DyServiceInstance{
		Service:    service,
		InstanceId: id,
		Endpoints:  map[string]string{"tcp": tcpEndpoint},
	}
}

func newRelayTestRouter(t *testing.T) (*gin.Engine, *Registry, *Catalog) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	registry := NewRegistry(nil, "test:discovery", time.Minute, nil)
	catalog := NewCatalog(registry, "relay")
	api := NewRelayAPI(registry, "relay", relayTestToken, time.Minute)

	router := gin.New()
	api.RegisterRoutes(router)
	return router, registry, catalog
}

func relayRequest(t *testing.T, router *gin.Engine, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(payload)
	} else {
		reader = bytes.NewReader(nil)
	}

	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestRelayAPIRegistersRelay(t *testing.T) {
	router, registry, catalog := newRelayTestRouter(t)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
		"endpoint": "relay-jp.solian.app",
		"port":     7443,
		"region":   "JP",
		"weight":   3,
		"healthy":  true,
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	var response struct {
		ID                   string `json:"id"`
		LeaseExpiresAtUnixMs int64  `json:"lease_expires_at_unix_ms"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.ID != "jp-01" {
		t.Fatalf("id = %q", response.ID)
	}
	if response.LeaseExpiresAtUnixMs <= time.Now().UnixMilli() {
		t.Fatalf("lease expiry = %d, want a future timestamp", response.LeaseExpiresAtUnixMs)
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("instances = %d, want 1", len(instances))
	}
	instance := instances[0]
	if got := Endpoint(instance, "tcp"); got != "relay-jp.solian.app:7443" {
		t.Fatalf("tcp endpoint = %q", got)
	}
	if instance.GetWeight() != 3 {
		t.Fatalf("weight = %d", instance.GetWeight())
	}
	if instance.GetMetadata()["region"] != "jp" {
		t.Fatalf("region = %q, want the normalized region", instance.GetMetadata()["region"])
	}
	// Health is the relay's own report: nothing here probes it.
	if !instance.GetHealthy() {
		t.Fatal("self-reported health must be stored as reported")
	}

	relays, err := catalog.List(t.Context())
	if err != nil {
		t.Fatalf("catalog List() error = %v", err)
	}
	if len(relays) != 1 || relays[0].ID != "jp-01" || relays[0].Port != 7443 || !relays[0].Healthy {
		t.Fatalf("catalog = %+v", relays)
	}
	if relays[0].Endpoint != "relay-jp.solian.app" || relays[0].Region != "jp" {
		t.Fatalf("catalog entry = %+v", relays[0])
	}
}

func TestRelayAPIReportsUnhealthyRelay(t *testing.T) {
	router, registry, _ := newRelayTestRouter(t)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/eu-01", relayTestToken, map[string]any{
		"endpoint": "relay-eu.solian.app",
		"port":     443,
		"healthy":  false,
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("instances = %d, want 1", len(instances))
	}
	if instances[0].GetHealthy() {
		t.Fatal("a relay reporting unhealthy must not be stored healthy")
	}
	if instances[0].GetWeight() != 1 {
		t.Fatalf("weight = %d, want the default", instances[0].GetWeight())
	}
}

func TestRelayAPIRejectsBadCredentials(t *testing.T) {
	router, registry, _ := newRelayTestRouter(t)
	body := map[string]any{"endpoint": "relay-jp.solian.app", "port": 443}

	for name, token := range map[string]string{"missing": "", "wrong": "nope"} {
		recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", token, body)
		if recorder.Code != http.StatusUnauthorized {
			t.Errorf("%s credential: status = %d, want 401", name, recorder.Code)
		}
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 0 {
		t.Fatalf("instances = %d, want none", len(instances))
	}
}

func TestRelayAPIRefusesWithoutConfiguredToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registry := NewRegistry(nil, "test:discovery", time.Minute, nil)
	router := gin.New()
	NewRelayAPI(registry, "relay", "  ", time.Minute).RegisterRoutes(router)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
		"endpoint": "relay-jp.solian.app",
		"port":     443,
	})
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}

func TestRelayAPIValidatesPayload(t *testing.T) {
	router, _, _ := newRelayTestRouter(t)

	cases := map[string]map[string]any{
		"missing endpoint": {"port": 443},
		"port too high":    {"endpoint": "relay-jp.solian.app", "port": 70000},
		"port zero":        {"endpoint": "relay-jp.solian.app", "port": 0},
	}
	for name, body := range cases {
		recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, body)
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, recorder.Code)
		}
	}

	recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, "not an object")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("malformed body: status = %d, want 400", recorder.Code)
	}
}

func TestRelayAPIDeregisters(t *testing.T) {
	router, registry, catalog := newRelayTestRouter(t)

	if recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
		"endpoint": "relay-jp.solian.app",
		"port":     7443,
		"healthy":  true,
	}); recorder.Code != http.StatusOK {
		t.Fatalf("register status = %d", recorder.Code)
	}

	recorder := relayRequest(t, router, http.MethodDelete, "/relays/jp-01", relayTestToken, nil)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 0 {
		t.Fatalf("instances = %d, want none after deregistration", len(instances))
	}
	relays, err := catalog.List(t.Context())
	if err != nil {
		t.Fatalf("catalog List() error = %v", err)
	}
	if len(relays) != 0 {
		t.Fatalf("catalog = %+v, want empty", relays)
	}

	// A withdrawal with a bad credential must not remove anything.
	if recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
		"endpoint": "relay-jp.solian.app",
		"port":     7443,
	}); recorder.Code != http.StatusOK {
		t.Fatalf("re-register status = %d", recorder.Code)
	}
	if recorder := relayRequest(t, router, http.MethodDelete, "/relays/jp-01", "wrong", nil); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized delete status = %d", recorder.Code)
	}
	instances, _ = registry.List(t.Context(), "relay")
	if len(instances) != 1 {
		t.Fatalf("instances = %d, want the relay to survive a rejected withdrawal", len(instances))
	}
}

func TestRegisterSelfReportedKeepsReportedHealth(t *testing.T) {
	registry := NewRegistry(nil, "test:discovery", time.Minute, nil)

	instance := relayInstance("relay", "jp-01", "relay-jp.solian.app:7443")
	instance.Healthy = true
	registered, _, err := registry.RegisterSelfReported(t.Context(), instance, time.Minute, true)
	if err != nil {
		t.Fatalf("RegisterSelfReported() error = %v", err)
	}
	if !registered.GetHealthy() {
		t.Fatal("RegisterSelfReported must store the reported health")
	}

	// The probing path still forces new instances to start unhealthy.
	probed := relayInstance("relay", "eu-01", "relay-eu.solian.app:443")
	probed.Healthy = true
	registered, _, err = registry.Register(t.Context(), probed, time.Minute)
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if registered.GetHealthy() {
		t.Fatal("Register must leave probing ownership of health")
	}
}

func TestRelayAPIRegistersFilesCapability(t *testing.T) {
	router, registry, catalog := newRelayTestRouter(t)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
		"endpoint": "relay-jp.solian.app",
		"port":     443,
		"region":   "JP",
		"healthy":  true,
		"files": map[string]any{
			"enabled":  true,
			"base_url": "https://cdn-jp.solian.app/",
			"healthy":  true,
		},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("instances = %d, want 1", len(instances))
	}
	metadata := instances[0].GetMetadata()
	if metadata[metadataRegion] != "jp" {
		t.Fatalf("region metadata = %q, want jp", metadata[metadataRegion])
	}
	if metadata[metadataFilesEnabled] != "true" ||
		metadata[metadataFilesBaseURL] != "https://cdn-jp.solian.app" ||
		metadata[metadataFilesHealthy] != "true" {
		t.Fatalf("files metadata = %+v", metadata)
	}

	relays, err := catalog.List(t.Context())
	if err != nil {
		t.Fatalf("catalog List() error = %v", err)
	}
	if len(relays) != 1 || relays[0].Files == nil {
		t.Fatalf("catalog = %+v, want a nested files capability", relays)
	}
	if !relays[0].Files.Enabled || relays[0].Files.BaseURL != "https://cdn-jp.solian.app" || !relays[0].Files.Healthy {
		t.Fatalf("catalog files = %+v", relays[0].Files)
	}

	payload, err := json.Marshal(relays[0])
	if err != nil {
		t.Fatalf("marshal relay: %v", err)
	}
	var decoded struct {
		Files *struct {
			Enabled bool   `json:"enabled"`
			BaseURL string `json:"base_url"`
			Healthy bool   `json:"healthy"`
		} `json:"files"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("decode relay: %v", err)
	}
	if decoded.Files == nil || !decoded.Files.Enabled ||
		decoded.Files.BaseURL != "https://cdn-jp.solian.app" || !decoded.Files.Healthy {
		t.Fatalf("JSON relay = %s, want the nested files object", payload)
	}
}

func TestRelayAPIRegistersProxyCapability(t *testing.T) {
	router, registry, catalog := newRelayTestRouter(t)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
		"endpoint": "relay-jp.solian.app",
		"port":     443,
		"healthy":  true,
		"files": map[string]any{
			"enabled":  true,
			"base_url": "https://cdn-jp.solian.app",
			"healthy":  true,
			"proxy":    true,
		},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 1 || instances[0].GetMetadata()[metadataFilesProxy] != "true" {
		t.Fatalf("proxy metadata = %+v", instances[0].GetMetadata())
	}

	relays, err := catalog.ListFiles(t.Context())
	if err != nil {
		t.Fatalf("catalog ListFiles() error = %v", err)
	}
	if len(relays) != 1 || relays[0].Files == nil || !relays[0].Files.Proxy {
		t.Fatalf("catalog = %+v, want files.proxy", relays)
	}

	payload, err := json.Marshal(relays[0])
	if err != nil {
		t.Fatalf("marshal relay: %v", err)
	}
	var decoded struct {
		Files *struct {
			Enabled bool `json:"enabled"`
			Proxy   bool `json:"proxy"`
		} `json:"files"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("decode relay: %v", err)
	}
	if decoded.Files == nil || !decoded.Files.Enabled || !decoded.Files.Proxy {
		t.Fatalf("JSON relay = %s, want files.proxy=true", payload)
	}

	// A relay that does not serve the proxy keeps advertising a plain /files.
	recorder = relayRequest(t, router, http.MethodPut, "/relays/jp-02", relayTestToken, map[string]any{
		"endpoint": "relay-jp-02.solian.app",
		"port":     443,
		"healthy":  true,
		"files": map[string]any{
			"enabled":  true,
			"base_url": "https://cdn-jp-02.solian.app",
			"healthy":  true,
		},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	relays, err = catalog.ListFiles(t.Context())
	if err != nil {
		t.Fatalf("catalog ListFiles() error = %v", err)
	}
	if len(relays) != 2 {
		t.Fatalf("relays = %+v, want both file relays", relays)
	}
	for _, relay := range relays {
		if relay.ID != "jp-02" {
			continue
		}
		if relay.Files == nil || !relay.Files.Enabled || relay.Files.Proxy {
			t.Fatalf("jp-02 files = %+v, want a plain file cache", relay.Files)
		}
	}
}

func TestRelayAPIRegistersMetrics(t *testing.T) {
	router, registry, catalog := newRelayTestRouter(t)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
		"endpoint": "relay-jp.solian.app",
		"port":     443,
		"healthy":  true,
		"metrics": map[string]any{
			"uptime_seconds":       42,
			"bytes_down":           99,
			"file_cache_bytes":     123,
			"file_cache_entries":   1,
			"file_cache_max_bytes": 1024,
		},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 1 || !json.Valid([]byte(instances[0].GetMetadata()[metadataMetrics])) {
		t.Fatalf("metrics metadata = %q", instances[0].GetMetadata()[metadataMetrics])
	}

	relays, err := catalog.List(t.Context())
	if err != nil {
		t.Fatalf("catalog List() error = %v", err)
	}
	if len(relays) != 1 || len(relays[0].Metrics) == 0 {
		t.Fatalf("catalog = %+v, want relay metrics", relays)
	}
	payload, err := json.Marshal(relays[0])
	if err != nil {
		t.Fatalf("marshal relay: %v", err)
	}
	for _, expected := range []string{`"uptime_seconds":42`, `"bytes_down":99`, `"file_cache_bytes":123`} {
		if !strings.Contains(string(payload), expected) {
			t.Fatalf("JSON relay = %s, missing %s", payload, expected)
		}
	}
}

func TestRelayAPIRejectsInvalidFilesBaseURL(t *testing.T) {
	router, registry, _ := newRelayTestRouter(t)

	for name, baseURL := range map[string]string{
		"relative": "cdn-jp.solian.app",
		"query":    "https://cdn-jp.solian.app?x=1",
		"fragment": "https://cdn-jp.solian.app#x",
		"scheme":   "ftp://cdn-jp.solian.app",
	} {
		recorder := relayRequest(t, router, http.MethodPut, "/relays/jp-01", relayTestToken, map[string]any{
			"endpoint": "relay-jp.solian.app",
			"port":     443,
			"files": map[string]any{
				"enabled":  true,
				"base_url": baseURL,
			},
		})
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s base URL: status = %d, want 400; body = %s", name, recorder.Code, recorder.Body.String())
		}
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 0 {
		t.Fatalf("instances = %d, want none after rejected registrations", len(instances))
	}
}

func TestRelayAPIRegistersFileOnlyRelay(t *testing.T) {
	router, registry, catalog := newRelayTestRouter(t)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/cdn-01", relayTestToken, map[string]any{
		"api_enabled": false,
		"region":      "jp",
		"healthy":     true,
		"files": map[string]any{
			"enabled":  true,
			"base_url": "https://cdn-jp.solian.app",
			"healthy":  true,
		},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	instances, err := registry.List(t.Context(), "relay")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("instances = %d, want 1", len(instances))
	}
	if endpoint := Endpoint(instances[0], "tcp"); endpoint != "" {
		t.Fatalf("tcp endpoint = %q, want none for a file-only relay", endpoint)
	}
	if instances[0].GetMetadata()[metadataAPIEnabled] != "false" {
		t.Fatalf("metadata = %+v, want api_enabled=false", instances[0].GetMetadata())
	}

	apiRelays, err := catalog.List(t.Context())
	if err != nil {
		t.Fatalf("catalog List() error = %v", err)
	}
	if len(apiRelays) != 0 {
		t.Fatalf("API catalog = %+v, want no file-only relay", apiRelays)
	}
	fileRelays, err := catalog.ListFiles(t.Context())
	if err != nil {
		t.Fatalf("catalog ListFiles() error = %v", err)
	}
	if len(fileRelays) != 1 || fileRelays[0].API || fileRelays[0].Endpoint != "" || fileRelays[0].Files == nil {
		t.Fatalf("file catalog = %+v", fileRelays)
	}

	payload, err := json.Marshal(fileRelays[0])
	if err != nil {
		t.Fatalf("marshal file relay: %v", err)
	}
	if strings.Contains(string(payload), `"endpoint"`) || !strings.Contains(string(payload), `"api":false`) {
		t.Fatalf("file-only JSON = %s, want no endpoint and api=false", payload)
	}
}

func TestRelayAPIRejectsFileOnlyWithoutFiles(t *testing.T) {
	router, _, _ := newRelayTestRouter(t)

	recorder := relayRequest(t, router, http.MethodPut, "/relays/cdn-01", relayTestToken, map[string]any{
		"api_enabled": false,
		"healthy":     true,
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", recorder.Code, recorder.Body.String())
	}
}
