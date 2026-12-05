package relay

import (
	"os"
	"strings"
	"testing"
	"time"
)

func validConfig() *Config {
	cfg := Config{
		Relay: RelayConfig{
			Listen:              ":7443",
			PublicHost:          "relay-jp.solian.app",
			PublicPort:          443,
			ID:                  "jp-01",
			Weight:              1,
			DialTimeout:         5 * time.Second,
			SNITimeout:          5 * time.Second,
			MaxClientHelloBytes: 8192,
			Upstreams:           []UpstreamRule{{SNI: "api.solian.app", Target: "api.solian.app:443"}},
		},
		Discovery: DiscoveryConfig{
			URL:               "https://api.solian.app",
			RegistrationToken: "secret",
		},
	}
	cfg.Normalize()
	return &cfg
}

func TestValidateRelayConfig(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cases := map[string]func(*Config){
		"missing listen":           func(c *Config) { c.Relay.Listen = "" },
		"public port out of range": func(c *Config) { c.Relay.PublicPort = 70000 },
		"zero dial timeout":        func(c *Config) { c.Relay.DialTimeout = 0 },
		"zero sni timeout":         func(c *Config) { c.Relay.SNITimeout = 0 },
		"zero max client hello":    func(c *Config) { c.Relay.MaxClientHelloBytes = 0 },
		"negative max connections": func(c *Config) { c.Relay.MaxConnections = -1 },
		"zero weight":              func(c *Config) { c.Relay.Weight = 0 },
		"no upstreams and no default": func(c *Config) {
			c.Relay.Upstreams = nil
			c.Relay.DefaultUpstream = ""
		},
		"upstream without sni":  func(c *Config) { c.Relay.Upstreams[0].SNI = "" },
		"upstream without port": func(c *Config) { c.Relay.Upstreams[0].Target = "api.solian.app" },
		"upstream empty target": func(c *Config) { c.Relay.Upstreams[0].Target = "" },
		"bad default upstream":  func(c *Config) { c.Relay.DefaultUpstream = "api.solian.app" },
		"discovery without url": func(c *Config) {
			c.Discovery.Enabled = true
			c.Discovery.URL = ""
		},
		"discovery with relative url": func(c *Config) {
			c.Discovery.Enabled = true
			c.Discovery.URL = "api.solian.app"
		},
		"discovery without token": func(c *Config) {
			c.Discovery.Enabled = true
			c.Discovery.RegistrationToken = ""
		},
		"discovery without public host": func(c *Config) {
			c.Discovery.Enabled = true
			c.Relay.PublicHost = ""
		},
	}

	for name, mutate := range cases {
		cfg := validConfig()
		mutate(cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestValidateRejectsDuplicateSNI(t *testing.T) {
	cfg := validConfig()
	cfg.Relay.Upstreams = append(cfg.Relay.Upstreams, UpstreamRule{
		SNI:    "API.Solian.App.", // same rule modulo case and trailing dot
		Target: "api.solian.app:443",
	})
	cfg.Normalize()
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("Validate() = %v, want a duplicate sni error", err)
	}
}

func TestNormalizeFillsIdentityAndCanonicalizesSNI(t *testing.T) {
	cfg := Config{
		Relay: RelayConfig{
			ID:        "  ",
			Region:    "  JP ",
			Listen:    " :7443 ",
			Upstreams: []UpstreamRule{{SNI: " API.Solian.App. ", Target: " api.solian.app:443 "}},
		},
	}
	cfg.Normalize()

	hostname, err := os.Hostname()
	if err != nil {
		t.Skipf("hostname unavailable: %v", err)
	}
	if cfg.Relay.ID != strings.TrimSpace(hostname) {
		t.Fatalf("Relay.ID = %q, want the hostname %q", cfg.Relay.ID, hostname)
	}
	if cfg.Relay.Region != "jp" || cfg.Relay.Listen != ":7443" {
		t.Fatalf("Relay = %+v, want trimmed listen and lowercased region", cfg.Relay)
	}
	if cfg.Relay.Upstreams[0].SNI != "api.solian.app" {
		t.Fatalf("Upstreams[0].SNI = %q, want a canonical SNI", cfg.Relay.Upstreams[0].SNI)
	}
	if cfg.Relay.Upstreams[0].Target != "api.solian.app:443" {
		t.Fatalf("Upstreams[0].Target = %q, want a trimmed target", cfg.Relay.Upstreams[0].Target)
	}

	// Normalize is idempotent.
	once := cfg
	cfg.Normalize()
	if cfg.Relay.Upstreams[0] != once.Relay.Upstreams[0] || cfg.Relay.Region != once.Relay.Region {
		t.Fatal("Normalize must be idempotent")
	}
}

func TestPublicAddress(t *testing.T) {
	cfg := validConfig()
	if got := cfg.Relay.PublicAddress(); got != "relay-jp.solian.app:443" {
		t.Fatalf("PublicAddress() = %q, want the dialed public address", got)
	}
}

func TestLoadSampleConfig(t *testing.T) {
	cfg, err := Load("../configs/relay.toml")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Relay.DialTimeout != 5*time.Second || cfg.Relay.SNITimeout != 5*time.Second {
		t.Fatalf("durations = %v/%v, want 5s", cfg.Relay.DialTimeout, cfg.Relay.SNITimeout)
	}
	if cfg.Relay.IdleTimeout != 0 || cfg.Relay.MaxConnections != 0 {
		t.Fatalf("bounds = %v/%d, want unlimited by default", cfg.Relay.IdleTimeout, cfg.Relay.MaxConnections)
	}
	if len(cfg.Relay.Upstreams) != 2 || cfg.Relay.Upstreams[0].SNI != "api.solian.app" {
		t.Fatalf("upstreams = %+v", cfg.Relay.Upstreams)
	}
	if !cfg.Discovery.Enabled || cfg.Discovery.URL != "https://api.solian.app" {
		t.Fatalf("discovery = %+v", cfg.Discovery)
	}
}

func TestLoadRejectsMissingFile(t *testing.T) {
	if _, err := Load("testdata/does-not-exist.toml"); err == nil {
		t.Fatal("Load() must fail when the config file is missing")
	}
}

func validFilesConfig(t *testing.T) FilesConfig {
	t.Helper()
	return FilesConfig{
		Enabled:        true,
		Listen:         "127.0.0.1:8080",
		PublicBaseURL:  "https://cdn-jp.solian.app",
		Origin:         "https://api.solian.app/drive",
		CacheDir:       t.TempDir(),
		CacheMaxBytes:  1 << 30,
		CacheTTL:       time.Hour,
		MaxObjectBytes: 1 << 20,
		RequestTimeout: 5 * time.Second,
		HealthPath:     "/health",
	}
}

func TestValidateRelayFilesConfig(t *testing.T) {
	cfg := validConfig()
	cfg.Relay.Files = validFilesConfig(t)
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid files config rejected: %v", err)
	}

	cases := map[string]func(*FilesConfig){
		"missing listen":           func(f *FilesConfig) { f.Listen = "" },
		"missing public base url":  func(f *FilesConfig) { f.PublicBaseURL = "" },
		"relative public base url": func(f *FilesConfig) { f.PublicBaseURL = "cdn-jp.solian.app" },
		"public base url query":    func(f *FilesConfig) { f.PublicBaseURL = "https://cdn-jp.solian.app?x=1" },
		"missing origin":           func(f *FilesConfig) { f.Origin = "" },
		"origin fragment":          func(f *FilesConfig) { f.Origin = "https://api.solian.app/drive#x" },
		"missing cache dir":        func(f *FilesConfig) { f.CacheDir = "" },
		"zero cache budget":        func(f *FilesConfig) { f.CacheMaxBytes = 0 },
		"zero cache ttl":           func(f *FilesConfig) { f.CacheTTL = 0 },
		"zero max object":          func(f *FilesConfig) { f.MaxObjectBytes = 0 },
		"max object above cache":   func(f *FilesConfig) { f.MaxObjectBytes = f.CacheMaxBytes + 1 },
		"zero request timeout":     func(f *FilesConfig) { f.RequestTimeout = 0 },
		"relative health path":     func(f *FilesConfig) { f.HealthPath = "health" },
		"relative health url":      func(f *FilesConfig) { f.HealthURL = "health" },
	}
	for name, mutate := range cases {
		cfg := validConfig()
		cfg.Relay.Files = validFilesConfig(t)
		mutate(&cfg.Relay.Files)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestValidateRelayProxyConfig(t *testing.T) {
	proxy := func(f *FilesConfig) {
		f.Proxy = ProxyConfig{
			Enabled:              true,
			SigningKey:           proxyConformanceKey,
			MaxObjectBytes:       1 << 20,
			MaxConcurrentFetches: 8,
		}
	}

	cfg := validConfig()
	cfg.Relay.Files = validFilesConfig(t)
	proxy(&cfg.Relay.Files)
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid proxy config rejected: %v", err)
	}

	cases := map[string]func(*FilesConfig){
		"proxy without files": func(f *FilesConfig) { f.Enabled = false },
		"short signing key":   func(f *FilesConfig) { f.Proxy.SigningKey = "too-short" },
		"zero max object":     func(f *FilesConfig) { f.Proxy.MaxObjectBytes = 0 },
		"max object above files": func(f *FilesConfig) {
			f.Proxy.MaxObjectBytes = f.MaxObjectBytes + 1
		},
		"zero fetches":     func(f *FilesConfig) { f.Proxy.MaxConcurrentFetches = 0 },
		"too many fetches": func(f *FilesConfig) { f.Proxy.MaxConcurrentFetches = maxProxyConcurrentFetches + 1 },
	}
	for name, mutate := range cases {
		cfg := validConfig()
		cfg.Relay.Files = validFilesConfig(t)
		proxy(&cfg.Relay.Files)
		mutate(&cfg.Relay.Files)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}

	// A disabled proxy validates nothing, even beside a disabled file cache.
	cfg = validConfig()
	cfg.Relay.Files = FilesConfig{Proxy: ProxyConfig{MaxConcurrentFetches: -1}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("disabled proxy config must be ignored: %v", err)
	}
}

func TestValidateRelayFilesConfigDisabledIgnoresFields(t *testing.T) {
	cfg := validConfig()
	cfg.Relay.Files = FilesConfig{
		Enabled:        false,
		Listen:         "",
		PublicBaseURL:  "not a url",
		Origin:         "also not a url",
		CacheDir:       "",
		CacheMaxBytes:  -1,
		CacheTTL:       -1,
		MaxObjectBytes: -1,
		RequestTimeout: -1,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("disabled files config must skip file validation: %v", err)
	}
}

func TestNormalizeFilesConfig(t *testing.T) {
	cfg := Config{Relay: RelayConfig{Files: FilesConfig{
		Listen:        " 127.0.0.1:8080 ",
		PublicBaseURL: " https://cdn-jp.solian.app/ ",
		Origin:        " https://api.solian.app/drive/ ",
		CacheDir:      " /var/cache ",
		HealthPath:    " health ",
		HealthURL:     " https://health.example/ ",
	}}}
	cfg.Normalize()
	files := cfg.Relay.Files
	if files.Listen != "127.0.0.1:8080" ||
		files.PublicBaseURL != "https://cdn-jp.solian.app" ||
		files.Origin != "https://api.solian.app/drive" ||
		files.CacheDir != "/var/cache" ||
		files.HealthPath != "/health" ||
		files.HealthURL != "https://health.example/" {
		t.Fatalf("normalized files = %+v", files)
	}
}

func fileOnlyConfig(t *testing.T) *Config {
	t.Helper()
	cfg := validConfig()
	disabled := false
	cfg.Relay.APIEnabled = &disabled
	cfg.Relay.Files = validFilesConfig(t)
	cfg.Relay.Listen = ""
	cfg.Relay.PublicHost = ""
	cfg.Relay.PublicPort = 0
	cfg.Relay.DialTimeout = 0
	cfg.Relay.SNITimeout = 0
	cfg.Relay.MaxClientHelloBytes = 0
	cfg.Relay.DefaultUpstream = ""
	cfg.Relay.Upstreams = nil
	return cfg
}

func TestValidateFileOnlyRelayConfig(t *testing.T) {
	if err := fileOnlyConfig(t).Validate(); err != nil {
		t.Fatalf("file-only relay rejected: %v", err)
	}
}

func TestFileOnlyRelayRequiresFiles(t *testing.T) {
	cfg := fileOnlyConfig(t)
	cfg.Relay.Files.Enabled = false
	if err := cfg.Validate(); err == nil {
		t.Fatal("a file-only relay without files enabled must be rejected")
	}
}

func TestRelayAPIDefaultsOn(t *testing.T) {
	if !validConfig().Relay.APIOn() {
		t.Fatal("an absent apiEnabled value must keep the L4 relay enabled")
	}
	disabled := false
	cfg := validConfig()
	cfg.Relay.APIEnabled = &disabled
	if cfg.Relay.APIOn() {
		t.Fatal("apiEnabled=false must disable the L4 relay")
	}
}
