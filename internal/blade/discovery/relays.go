package discovery

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strconv"
	"strings"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"srv.solsynth.dev/sosys/blade/logging"
)

// defaultRelayService is the registry service name relays register under.
const defaultRelayService = "relay"

// Relay metadata keys carrying the optional HTTP file cache capability.
const (
	metadataRegion       = "region"
	metadataFilesEnabled = "files_enabled"
	metadataFilesBaseURL = "files_base_url"
	metadataFilesHealthy = "files_healthy"
	metadataFilesProxy   = "files_proxy"
	metadataAPIEnabled   = "api_enabled"
	metadataMetrics      = "metrics"
)

// Relay is one relay node as exposed to clients. Endpoint is the host only;
// clients add Port themselves. File-only relays omit both and set API=false.
type Relay struct {
	ID       string          `json:"id"`
	Endpoint string          `json:"endpoint,omitempty"`
	Port     int             `json:"port,omitempty"`
	Region   string          `json:"region"`
	Weight   int32           `json:"weight"`
	Healthy  bool            `json:"healthy"`
	API      bool            `json:"api"`
	Files    *RelayFiles     `json:"files,omitempty"`
	Metrics  json.RawMessage `json:"metrics,omitempty"`
}

// RelayFiles is the relay's HTTP file cache as exposed to clients. BaseURL is
// the externally reachable prefix; clients append /files/<id>.
type RelayFiles struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	Healthy bool   `json:"healthy"`
	// Proxy reports that BaseURL also serves signed third-party images under
	// /proxy/<sig>/<target>. /files keeps working either way.
	Proxy bool `json:"proxy,omitempty"`
}

// Catalog projects the registry's relay instances into the shape clients
// consume at GET /relays.
type Catalog struct {
	registry    *Registry
	serviceName string
}

// NewCatalog builds a catalog over the shared registry. An empty service name
// falls back to "relay".
func NewCatalog(registry *Registry, serviceName string) *Catalog {
	if strings.TrimSpace(serviceName) == "" {
		serviceName = defaultRelayService
	}
	return &Catalog{registry: registry, serviceName: strings.ToLower(strings.TrimSpace(serviceName))}
}

// List returns every API-capable relay, sorted by id. File-only relays are
// excluded: clients dial the returned endpoint and port as an L4 relay.
func (c *Catalog) List(ctx context.Context) ([]Relay, error) {
	return c.list(ctx, false)
}

// ListFiles returns every relay that advertises a file cache, including
// file-only nodes without an L4 tcp endpoint. The result is never nil.
func (c *Catalog) ListFiles(ctx context.Context) ([]Relay, error) {
	return c.list(ctx, true)
}

func (c *Catalog) list(ctx context.Context, filesOnly bool) ([]Relay, error) {
	relays := make([]Relay, 0)
	if c == nil || c.registry == nil {
		return relays, nil
	}

	instances, err := c.registry.List(ctx, c.serviceName)
	if err != nil {
		return nil, err
	}

	relays = make([]Relay, 0, len(instances))
	for _, instance := range instances {
		relay, ok := projectRelay(instance)
		if !ok {
			continue
		}
		if filesOnly {
			if relay.Files == nil {
				continue
			}
		} else if !relay.API {
			continue
		}
		relays = append(relays, relay)
	}

	sort.Slice(relays, func(i, j int) bool { return relays[i].ID < relays[j].ID })
	return relays, nil
}

// projectRelay maps one registry instance to the public shape. A node with
// neither an L4 endpoint nor a file cache is not useful to any client.
func projectRelay(instance *gen.DyServiceInstance) (Relay, bool) {
	host, port, hasTCP := relayAddress(instance)
	relay := Relay{
		ID:      instance.GetInstanceId(),
		Region:  instance.GetMetadata()[metadataRegion],
		Weight:  instance.GetWeight(),
		Healthy: instance.GetHealthy(),
	}
	if hasTCP {
		relay.Endpoint = host
		relay.Port = port
	}
	if baseURL, ok := normalizeRelayFilesBaseURL(instance.GetMetadata()[metadataFilesBaseURL]); ok &&
		instance.GetMetadata()[metadataFilesEnabled] == "true" {
		relay.Files = &RelayFiles{
			Enabled: true,
			BaseURL: baseURL,
			Healthy: instance.GetMetadata()[metadataFilesHealthy] == "true",
			Proxy:   instance.GetMetadata()[metadataFilesProxy] == "true",
		}
	}
	if raw := instance.GetMetadata()[metadataMetrics]; raw != "" && json.Valid([]byte(raw)) {
		relay.Metrics = json.RawMessage(raw)
	}
	relay.API = hasTCP && instance.GetMetadata()[metadataAPIEnabled] != "false"
	if !relay.API && relay.Files == nil {
		logging.Log.Debug().
			Str("instance", instance.GetInstanceId()).
			Str("tcp", Endpoint(instance, "tcp")).
			Msg("Skipping relay instance with neither an API nor a file endpoint")
		return Relay{}, false
	}
	return relay, true
}

// relayAddress parses the instance's tcp endpoint into host and port.
func relayAddress(instance *gen.DyServiceInstance) (string, int, bool) {
	endpoint := Endpoint(instance, "tcp")
	if endpoint == "" {
		return "", 0, false
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" {
		return "", 0, false
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return "", 0, false
	}
	return host, number, true
}
