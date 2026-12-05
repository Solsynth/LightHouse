// Package relay implements Blade's L4 relay node. A relay accepts TCP
// connections, peeks the cleartext TLS ClientHello for the requested SNI,
// picks an upstream from a static allowlist, and copies bytes verbatim in both
// directions. TLS stays end-to-end: the relay never terminates it, never sees
// plaintext, and replays the bytes it read while peeking.
package relay

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

const (
	defaultListenAddr          = ":443"
	defaultSNITimeout          = 5 * time.Second
	defaultDialTimeout         = 5 * time.Second
	defaultMaxClientHelloBytes = 8192
	defaultProxyObjectBytes    = int64(32 << 20)
	defaultProxyConcurrency    = 16
	minProxySigningKeyBytes    = 32
	maxProxyConcurrentFetches  = 1024
)

const (
	defaultFilesListen         = ":8080"
	defaultFilesCacheDir       = "/var/cache/blade-relay"
	defaultFilesCacheMaxBytes  = int64(10 << 30)
	defaultFilesCacheTTL       = time.Hour
	defaultFilesMaxObjectBytes = int64(512 << 20)
	defaultFilesRequestTimeout = 30 * time.Second
	defaultFilesHealthPath     = "/health"
)

// Config is the full relay configuration, loaded from a single TOML file.
type Config struct {
	Relay     RelayConfig     `mapstructure:"relay"`
	Discovery DiscoveryConfig `mapstructure:"discovery"`
	Log       LogConfig       `mapstructure:"log"`
}

// RelayConfig holds the listener, the advertised public address, the resource
// bounds, the SNI allowlist, and the optional HTTP file cache.
type RelayConfig struct {
	Listen              string         `mapstructure:"listen"`
	PublicHost          string         `mapstructure:"publicHost"`
	PublicPort          int            `mapstructure:"publicPort"`
	ID                  string         `mapstructure:"id"`
	Region              string         `mapstructure:"region"`
	Weight              int32          `mapstructure:"weight"`
	MaxConnections      int64          `mapstructure:"maxConnections"`
	DialTimeout         time.Duration  `mapstructure:"dialTimeout"`
	IdleTimeout         time.Duration  `mapstructure:"idleTimeout"`
	SNITimeout          time.Duration  `mapstructure:"sniTimeout"`
	MaxClientHelloBytes int            `mapstructure:"maxClientHelloBytes"`
	DefaultUpstream     string         `mapstructure:"defaultUpstream"`
	Upstreams           []UpstreamRule `mapstructure:"upstreams"`
	Files               FilesConfig    `mapstructure:"files"`
	// APIEnabled opts the L4 SNI relay in or out. Nil keeps the historical
	// behavior (enabled). A file-only relay sets it to false and leaves the
	// L4 listener unstarted; it still registers its file capability.
	APIEnabled *bool `mapstructure:"apiEnabled"`
}

// FilesConfig configures the HTTP file cache the relay exposes alongside its
// L4 SNI routing. It is opt-in: when disabled the relay adds no listener and
// advertises no file capability.
type FilesConfig struct {
	Enabled        bool          `mapstructure:"enabled"`
	Listen         string        `mapstructure:"listen"`
	PublicBaseURL  string        `mapstructure:"publicBaseUrl"`
	Origin         string        `mapstructure:"origin"`
	CacheDir       string        `mapstructure:"cacheDir"`
	CacheMaxBytes  int64         `mapstructure:"cacheMaxBytes"`
	CacheTTL       time.Duration `mapstructure:"cacheTtl"`
	MaxObjectBytes int64         `mapstructure:"maxObjectBytes"`
	RequestTimeout time.Duration `mapstructure:"requestTimeout"`
	HealthPath     string        `mapstructure:"healthPath"`
	HealthURL      string        `mapstructure:"healthUrl"`
	TLSSkipVerify  bool          `mapstructure:"tlsSkipVerify"`
	Proxy          ProxyConfig   `mapstructure:"proxy"`
}

// ProxyConfig opts the file listener into serving HMAC-signed third-party
// images. A URL is usable only when signed with SigningKey, so the listener
// cannot be driven as an open proxy; outbound fetches are still guarded by the
// SSRF predicate, a content-type allowlist and the concurrency bound.
type ProxyConfig struct {
	Enabled              bool   `mapstructure:"enabled"`
	SigningKey           string `mapstructure:"signingKey"`
	MaxObjectBytes       int64  `mapstructure:"maxObjectBytes"`
	MaxConcurrentFetches int    `mapstructure:"maxConcurrentFetches"`
}

// UpstreamRule maps one SNI to one host:port origin. The target must carry an
// explicit port; there is no implicit 443.
type UpstreamRule struct {
	SNI    string `mapstructure:"sni"`
	Target string `mapstructure:"target"`
}

// PublicAddress is the address clients dial and the catalog publishes.
func (c RelayConfig) PublicAddress() string {
	return net.JoinHostPort(c.PublicHost, strconv.Itoa(c.PublicPort))
}

// APIOn reports whether this node runs the L4 SNI relay. Absent configuration
// means enabled, so existing relay files keep working unchanged.
func (c RelayConfig) APIOn() bool {
	return c.APIEnabled == nil || *c.APIEnabled
}

// DiscoveryConfig configures how this relay announces itself to the gateway.
//
// The gateway is reached over its public HTTPS entry, so a relay needs no
// cluster-network access and no inbound port beyond the one clients already
// dial. The service name, lease, and instance path are the gateway's business.
type DiscoveryConfig struct {
	Enabled           bool   `mapstructure:"enabled"`
	URL               string `mapstructure:"url"`
	TLSSkipVerify     bool   `mapstructure:"tlsSkipVerify"`
	RegistrationToken string `mapstructure:"registrationToken"`
}

// LogConfig selects the log output format.
type LogConfig struct {
	Pretty bool `mapstructure:"pretty"`
}

// Load reads and validates the relay configuration at path.
func Load(path string) (*Config, error) {
	viper.Reset()
	viper.SetConfigType("toml")
	viper.SetConfigFile(path)

	viper.SetDefault("relay.listen", defaultListenAddr)
	viper.SetDefault("relay.publicHost", "")
	viper.SetDefault("relay.publicPort", 443)
	viper.SetDefault("relay.id", "")
	viper.SetDefault("relay.region", "")
	viper.SetDefault("relay.weight", 1)
	viper.SetDefault("relay.maxConnections", 0)
	viper.SetDefault("relay.dialTimeout", defaultDialTimeout)
	viper.SetDefault("relay.idleTimeout", time.Duration(0))
	viper.SetDefault("relay.sniTimeout", defaultSNITimeout)
	viper.SetDefault("relay.maxClientHelloBytes", defaultMaxClientHelloBytes)
	viper.SetDefault("relay.defaultUpstream", "")
	viper.SetDefault("relay.upstreams", []UpstreamRule{})

	viper.SetDefault("relay.files.enabled", false)
	viper.SetDefault("relay.files.listen", defaultFilesListen)
	viper.SetDefault("relay.files.publicBaseUrl", "")
	viper.SetDefault("relay.files.origin", "")
	viper.SetDefault("relay.files.cacheDir", defaultFilesCacheDir)
	viper.SetDefault("relay.files.cacheMaxBytes", defaultFilesCacheMaxBytes)
	viper.SetDefault("relay.files.cacheTtl", defaultFilesCacheTTL)
	viper.SetDefault("relay.files.maxObjectBytes", defaultFilesMaxObjectBytes)
	viper.SetDefault("relay.files.requestTimeout", defaultFilesRequestTimeout)
	viper.SetDefault("relay.files.healthPath", defaultFilesHealthPath)
	viper.SetDefault("relay.files.healthUrl", "")
	viper.SetDefault("relay.files.tlsSkipVerify", false)

	viper.SetDefault("relay.files.proxy.enabled", false)
	viper.SetDefault("relay.files.proxy.signingKey", "")
	viper.SetDefault("relay.files.proxy.maxObjectBytes", defaultProxyObjectBytes)
	viper.SetDefault("relay.files.proxy.maxConcurrentFetches", defaultProxyConcurrency)

	viper.SetDefault("discovery.enabled", false)
	viper.SetDefault("discovery.url", "")
	viper.SetDefault("discovery.tlsSkipVerify", false)
	viper.SetDefault("discovery.registrationToken", "")

	viper.SetDefault("log.pretty", false)

	if err := viper.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read relay config: %w", err)
	}

	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal relay config: %w", err)
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Normalize canonicalizes every field that is matched or dialed later: SNI
// keys are lowercased with trailing dots stripped, addresses are trimmed, and
// a missing relay id falls back to the hostname. It is idempotent.
func (c *Config) Normalize() {
	c.Relay.Listen = strings.TrimSpace(c.Relay.Listen)
	c.Relay.PublicHost = strings.TrimSpace(c.Relay.PublicHost)
	c.Relay.Region = strings.ToLower(strings.TrimSpace(c.Relay.Region))
	c.Relay.DefaultUpstream = strings.TrimSpace(c.Relay.DefaultUpstream)
	if c.Relay.ID = strings.TrimSpace(c.Relay.ID); c.Relay.ID == "" {
		if host, err := os.Hostname(); err == nil {
			c.Relay.ID = strings.TrimSpace(host)
		}
	}
	for i := range c.Relay.Upstreams {
		c.Relay.Upstreams[i].SNI = NormalizeSNI(c.Relay.Upstreams[i].SNI)
		c.Relay.Upstreams[i].Target = strings.TrimSpace(c.Relay.Upstreams[i].Target)
	}

	c.Discovery.URL = strings.TrimRight(strings.TrimSpace(c.Discovery.URL), "/")

	c.Relay.Files.Listen = strings.TrimSpace(c.Relay.Files.Listen)
	c.Relay.Files.PublicBaseURL = strings.TrimRight(strings.TrimSpace(c.Relay.Files.PublicBaseURL), "/")
	c.Relay.Files.Origin = strings.TrimRight(strings.TrimSpace(c.Relay.Files.Origin), "/")
	c.Relay.Files.CacheDir = strings.TrimSpace(c.Relay.Files.CacheDir)
	c.Relay.Files.HealthPath = strings.TrimSpace(c.Relay.Files.HealthPath)
	c.Relay.Files.HealthURL = strings.TrimSpace(c.Relay.Files.HealthURL)
	if c.Relay.Files.HealthPath != "" && !strings.HasPrefix(c.Relay.Files.HealthPath, "/") {
		c.Relay.Files.HealthPath = "/" + c.Relay.Files.HealthPath
	}
}

// NormalizeSNI is the single SNI comparison rule: case-insensitive, trailing
// dots ignored. Both the allowlist and the peeked ClientHello go through it.
func NormalizeSNI(sni string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(sni), "."))
}

// Validate returns the first configuration error, or nil. Load calls it, so a
// loaded Config is always usable.
func (c *Config) Validate() error {
	apiEnabled := c.Relay.APIOn()
	if !apiEnabled && !c.Relay.Files.Enabled {
		return fmt.Errorf("relay.apiEnabled=false requires relay.files.enabled=true")
	}
	if c.Relay.Weight < 1 {
		return fmt.Errorf("relay.weight must be greater than zero")
	}
	if apiEnabled {
		if c.Relay.Listen == "" {
			return fmt.Errorf("relay.listen is required")
		}
		if c.Relay.PublicPort < 1 || c.Relay.PublicPort > 65535 {
			return fmt.Errorf("relay.publicPort must be between 1 and 65535, got %d", c.Relay.PublicPort)
		}
		if c.Relay.DialTimeout <= 0 {
			return fmt.Errorf("relay.dialTimeout must be positive")
		}
		if c.Relay.SNITimeout <= 0 {
			return fmt.Errorf("relay.sniTimeout must be positive")
		}
		if c.Relay.MaxClientHelloBytes <= 0 {
			return fmt.Errorf("relay.maxClientHelloBytes must be positive")
		}
		if c.Relay.MaxConnections < 0 {
			return fmt.Errorf("relay.maxConnections must not be negative")
		}
		if len(c.Relay.Upstreams) == 0 && c.Relay.DefaultUpstream == "" {
			return fmt.Errorf("at least one relay.upstreams rule or relay.defaultUpstream is required")
		}
		if c.Relay.DefaultUpstream != "" {
			if err := validateTarget("relay.defaultUpstream", c.Relay.DefaultUpstream); err != nil {
				return err
			}
		}

		seen := make(map[string]struct{}, len(c.Relay.Upstreams))
		for _, rule := range c.Relay.Upstreams {
			if rule.SNI == "" {
				return fmt.Errorf("relay.upstreams entry is missing sni")
			}
			if err := validateTarget("relay.upstreams."+rule.SNI, rule.Target); err != nil {
				return err
			}
			if _, duplicate := seen[rule.SNI]; duplicate {
				return fmt.Errorf("relay.upstreams contains duplicate sni %q", rule.SNI)
			}
			seen[rule.SNI] = struct{}{}
		}
	}

	if c.Discovery.Enabled {
		parsed, err := url.Parse(c.Discovery.URL)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("discovery.url must be an absolute http(s) URL, got %q", c.Discovery.URL)
		}
		if c.Discovery.RegistrationToken == "" {
			return fmt.Errorf("discovery.registrationToken is required when discovery is enabled")
		}
		if apiEnabled && c.Relay.PublicHost == "" {
			return fmt.Errorf("relay.publicHost is required when discovery is enabled")
		}
		if c.Relay.ID == "" {
			return fmt.Errorf("relay.id is required when discovery is enabled and the hostname is unavailable")
		}
	}
	if err := validateProxyConfig(c.Relay.Files); err != nil {
		return err
	}
	if err := validateFilesConfig(c.Relay.Files); err != nil {
		return err
	}
	return nil
}

// validateFilesConfig checks the opt-in HTTP file cache. A disabled cache
// validates nothing: deployments may keep placeholder values around.
func validateFilesConfig(files FilesConfig) error {
	if !files.Enabled {
		return nil
	}
	if files.Listen == "" {
		return fmt.Errorf("relay.files.listen is required when files are enabled")
	}
	if err := validateFilesURL("relay.files.publicBaseUrl", files.PublicBaseURL); err != nil {
		return err
	}
	if err := validateFilesURL("relay.files.origin", files.Origin); err != nil {
		return err
	}
	if files.CacheDir == "" {
		return fmt.Errorf("relay.files.cacheDir is required when files are enabled")
	}
	if files.CacheMaxBytes <= 0 {
		return fmt.Errorf("relay.files.cacheMaxBytes must be positive")
	}
	if files.CacheTTL <= 0 {
		return fmt.Errorf("relay.files.cacheTtl must be positive")
	}
	if files.MaxObjectBytes <= 0 || files.MaxObjectBytes > files.CacheMaxBytes {
		return fmt.Errorf("relay.files.maxObjectBytes must be positive and at most relay.files.cacheMaxBytes")
	}
	if files.RequestTimeout <= 0 {
		return fmt.Errorf("relay.files.requestTimeout must be positive")
	}
	if files.HealthURL != "" {
		if err := validateFilesURL("relay.files.healthUrl", files.HealthURL); err != nil {
			return err
		}
	} else if !strings.HasPrefix(files.HealthPath, "/") {
		return fmt.Errorf("relay.files.healthPath must start with /")
	}
	return nil
}

// validateProxyConfig checks the opt-in third-party media proxy. It runs
// before the file-cache early return because the proxy requires the file
// listener: it is an add-on to a file-cache node, not a standalone listener.
func validateProxyConfig(files FilesConfig) error {
	proxy := files.Proxy
	if !proxy.Enabled {
		return nil
	}
	if !files.Enabled {
		return fmt.Errorf("relay.files.proxy.enabled requires relay.files.enabled")
	}
	if len(proxy.SigningKey) < minProxySigningKeyBytes {
		return fmt.Errorf("relay.files.proxy.signingKey must be at least %d bytes", minProxySigningKeyBytes)
	}
	if proxy.MaxObjectBytes <= 0 || proxy.MaxObjectBytes > files.MaxObjectBytes {
		return fmt.Errorf("relay.files.proxy.maxObjectBytes must be positive and at most relay.files.maxObjectBytes")
	}
	if proxy.MaxConcurrentFetches < 1 || proxy.MaxConcurrentFetches > maxProxyConcurrentFetches {
		return fmt.Errorf("relay.files.proxy.maxConcurrentFetches must be between 1 and %d", maxProxyConcurrentFetches)
	}
	return nil
}

// validateFilesURL requires an absolute http(s) URL with a host and without a
// query or fragment: the relay appends cache paths to it verbatim.
func validateFilesURL(field, value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("%s must be an absolute http(s) URL, got %q", field, value)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%s must not carry a query or fragment, got %q", field, value)
	}
	return nil
}

func validateTarget(field, target string) error {
	if target == "" {
		return fmt.Errorf("%s is required", field)
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return fmt.Errorf("%s must be host:port: %w", field, err)
	}
	if host == "" {
		return fmt.Errorf("%s must include a host", field)
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("%s must include a port between 1 and 65535", field)
	}
	return nil
}
