package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig_SpecialRoutesIncludesWS(t *testing.T) {
	cfg, err := Load("../configs/config.toml")
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	if len(cfg.Routes) == 0 {
		t.Fatalf("expected routes to be loaded, got 0")
	}

	foundWS := false
	for _, r := range cfg.Routes {
		if r.Path == "/ws" {
			foundWS = true
			break
		}
	}
	if foundWS {
		t.Fatalf("expected /ws to be handled by websocket, not routes; got: %+v", cfg.Routes)
	}

	if !cfg.WebSocket.Enabled {
		t.Fatal("expected websocket.enabled=true")
	}
	if cfg.WebSocket.Path != "/ws" {
		t.Fatalf("expected websocket.path=/ws, got %q", cfg.WebSocket.Path)
	}
	if cfg.WebSocket.AuthService != "stargate" {
		t.Fatalf("expected websocket.authService=stargate, got %q", cfg.WebSocket.AuthService)
	}
}

func TestLoadConfig_RateLimit(t *testing.T) {
	toml := `
[rateLimit]
enabled = true
requestsPerMinute = 60
burstAllowance = 5
mutationRequestsPerMinute = 12
mutationBurstAllowance = 3
challengeRequestsPerMinute = 2
challengeBurstAllowance = 1
captchaGraceSeconds = 120
captchaJwksUrl = "http://stargate:5000/.well-known/jwks"
captchaIssuer = "https://api.example"
captchaAudience = "https://app.example"
`
	path := filepath.Join(t.TempDir(), "rate.toml")
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	rl := cfg.RateLimit
	if !rl.Enabled || rl.RequestsPerMinute != 60 || rl.BurstAllowance != 5 ||
		rl.MutationRequestsPerMinute != 12 || rl.MutationBurstAllowance != 3 ||
		rl.ChallengeRequestsPerMinute != 2 || rl.ChallengeBurstAllowance != 1 ||
		rl.CaptchaGraceSeconds != 120 || rl.CaptchaCookieName != "CaptchaToken" ||
		rl.CaptchaJWKSURL != "http://stargate:5000/.well-known/jwks" ||
		rl.CaptchaIssuer != "https://api.example" || rl.CaptchaAudience != "https://app.example" {
		t.Fatalf("rate limit config = %+v", rl)
	}
}

func TestLoadConfig_RateLimitDefaults(t *testing.T) {
	toml := `
[rateLimit]
enabled = true
`
	path := filepath.Join(t.TempDir(), "rate-defaults.toml")
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	rl := cfg.RateLimit
	if rl.RequestsPerMinute != 240 || rl.BurstAllowance != 30 ||
		rl.MutationRequestsPerMinute != 60 || rl.MutationBurstAllowance != 15 ||
		rl.ChallengeRequestsPerMinute != 4 || rl.ChallengeBurstAllowance != 1 ||
		rl.CaptchaGraceSeconds != 300 || rl.CaptchaCookieName != "CaptchaToken" {
		t.Fatalf("rate limit defaults = %+v", rl)
	}
}

func TestLoadConfig_Websites(t *testing.T) {
	toml := `
[websites]
captchaPageUrl = "https://id.solian.app/auth/captcha"

[[websites.domains]]
host = "ID.solian.app"
service = "stargate"

[[websites.domains.routes]]
path = "/docs"
prefix = true
target = "/"
upstream = "https://docs.example.com"

[[websites.domains]]
host = "solian.app"
upstream = "http://floatland:3000"
`
	path := filepath.Join(t.TempDir(), "websites.toml")
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	w := cfg.Websites
	if w.CaptchaPageURL != "https://id.solian.app/auth/captcha" {
		t.Fatalf("captchaPageUrl = %q", w.CaptchaPageURL)
	}
	if len(w.Domains) != 2 {
		t.Fatalf("domains = %+v", w.Domains)
	}
	first := w.Domains[0]
	if NormalizeWebsiteHost(first.Host) != "id.solian.app" || first.Service != "stargate" || len(first.Routes) != 1 {
		t.Fatalf("first domain = %+v", first)
	}
	route := first.Routes[0]
	if route.Path != "/docs" || !route.Prefix || route.Target != "/" || route.Upstream != "https://docs.example.com" {
		t.Fatalf("route = %+v", route)
	}
	second := w.Domains[1]
	if second.Host != "solian.app" || second.Upstream != "http://floatland:3000" {
		t.Fatalf("second domain = %+v", second)
	}
}

func TestLoadConfig_LegacyKeysStillSupported(t *testing.T) {
	toml := `
[grpcServer]
enabled = true
port = "7001"

[websocketGateway]
enabled = true
path = "/ws"
authService = "pass"
maxMessageBytes = 1234

[[specialRoutes.routes]]
path = "/legacy"
service = "pass"
target = "/auth/legacy"
prefix = false

[maintaince]
enabled = true
mode = "service"
services = ["sphere"]
`
	tmpPath := filepath.Join(t.TempDir(), "legacy.toml")
	if err := os.WriteFile(tmpPath, []byte(toml), 0644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("failed to load legacy config: %v", err)
	}

	if !cfg.GRPC.Enabled || cfg.GRPC.Port != "7001" {
		t.Fatalf("expected grpc from legacy key, got %+v", cfg.GRPC)
	}
	if !cfg.WebSocket.Enabled || cfg.WebSocket.Path != "/ws" || cfg.WebSocket.MaxMessageBytes != 1234 {
		t.Fatalf("expected websocket from legacy key, got %+v", cfg.WebSocket)
	}
	if len(cfg.Routes) != 1 || cfg.Routes[0].Path != "/legacy" {
		t.Fatalf("expected routes from legacy key, got %+v", cfg.Routes)
	}
	if !cfg.Maintenance.Enabled || cfg.Maintenance.Mode != "service" || len(cfg.Maintenance.Services) != 1 || cfg.Maintenance.Services[0] != "sphere" {
		t.Fatalf("expected maintenance from legacy key, got %+v", cfg.Maintenance)
	}
}

func TestLoadConfig_MaintenanceMode(t *testing.T) {
	toml := `
[maintenance]
enabled = true
mode = "full"
services = ["sphere", "pass"]
`

	tmpPath := filepath.Join(t.TempDir(), "maintenance.toml")
	if err := os.WriteFile(tmpPath, []byte(toml), 0644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	if !cfg.Maintenance.Enabled {
		t.Fatal("expected maintenance.enabled=true")
	}
	if cfg.Maintenance.Mode != "full" {
		t.Fatalf("expected maintenance.mode=full, got %q", cfg.Maintenance.Mode)
	}
	if len(cfg.Maintenance.Services) != 2 {
		t.Fatalf("expected 2 maintenance services, got %d", len(cfg.Maintenance.Services))
	}
}

func TestLoadConfig_Discovery(t *testing.T) {
	toml := `
[discovery]
enabled = true
prefix = "test:discovery"
leaseSeconds = 45
leaderLeaseSeconds = 20
registrationToken = "service-secret"
`
	tmpPath := filepath.Join(t.TempDir(), "discovery.toml")
	if err := os.WriteFile(tmpPath, []byte(toml), 0644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if !cfg.Discovery.Enabled || cfg.Discovery.Prefix != "test:discovery" || cfg.Discovery.LeaseSeconds != 45 || cfg.Discovery.LeaderLeaseSeconds != 20 || cfg.Discovery.RegistrationToken != "service-secret" {
		t.Fatalf("unexpected discovery config: %+v", cfg.Discovery)
	}
}

func TestLoadConfig_DiscoveryAliases(t *testing.T) {
	toml := `
[discovery]
aliases = { Dist = "Express", passport = "pass" }
`
	tmpPath := filepath.Join(t.TempDir(), "aliases.toml")
	if err := os.WriteFile(tmpPath, []byte(toml), 0644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if len(cfg.Discovery.Aliases) != 2 || cfg.Discovery.Aliases["dist"] != "express" || cfg.Discovery.Aliases["passport"] != "pass" {
		t.Fatalf("unexpected aliases: %+v", cfg.Discovery.Aliases)
	}
}

func TestLoadConfig_RejectsAliasChains(t *testing.T) {
	toml := `
[discovery]
aliases = { dist = "express", express = "drive" }
`
	tmpPath := filepath.Join(t.TempDir(), "aliases.toml")
	if err := os.WriteFile(tmpPath, []byte(toml), 0644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	if _, err := Load(tmpPath); err == nil {
		t.Fatal("expected a chained alias to be rejected")
	}
}

func TestLoadConfig_ConfigHubEntriesKeepDottedNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	toml := `
[cache]
redisUrl = "redis://cache:6379/1"

[configHub]
prefix = "blade:confighub"
[[configHub.entries]]
name = "edgeWorker.secret"
secret = true
[[configHub.entries]]
name = "edgeWorker.target"
value = "https://worker.example.com"
[[configHub.entries]]
name = "mediaProxy.signingKey"
secret = true
value = "pinned"
`
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.ConfigHub.Entries) != 3 {
		t.Fatalf("entries = %+v, want 3", cfg.ConfigHub.Entries)
	}
	byName := map[string]ConfigHubEntry{}
	for _, entry := range cfg.ConfigHub.Entries {
		byName[entry.Name] = entry
	}
	if entry := byName["edgeWorker.secret"]; !entry.Secret || entry.Value != "" {
		t.Fatalf("edgeWorker.secret = %+v", entry)
	}
	if entry := byName["edgeWorker.target"]; entry.Value != "https://worker.example.com" || entry.Secret {
		t.Fatalf("edgeWorker.target = %+v", entry)
	}
	if entry := byName["mediaProxy.signingKey"]; !entry.Secret || entry.Value != "pinned" {
		t.Fatalf("mediaProxy.signingKey = %+v", entry)
	}
}

func TestLoadConfig_WebsitesRiskRules(t *testing.T) {
	toml := `
[websites]
captchaPageUrl = "https://id.solian.app/auth/captcha"

[[websites.domains]]
host = "src.solsynth.dev"
upstream = "http://sweetcompute:3000"
risk = "high"

[[websites.domains.riskRules]]
path = "/compare"
prefix = true
risk = "always"

[[websites.domains.riskRules]]
path = "^/[^/]+/[^/]+/compare(/|$)"
regex = true
risk = "strict"
`
	path := filepath.Join(t.TempDir(), "websites-risk.toml")
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.Websites.Domains) != 1 {
		t.Fatalf("domains = %+v", cfg.Websites.Domains)
	}
	site := cfg.Websites.Domains[0]
	if site.Risk != "high" || len(site.RiskRules) != 2 {
		t.Fatalf("site = %+v", site)
	}
	first, second := site.RiskRules[0], site.RiskRules[1]
	if first.Path != "/compare" || !first.Prefix || first.Risk != "always" || first.Regex {
		t.Fatalf("first risk rule = %+v", first)
	}
	if second.Path != "^/[^/]+/[^/]+/compare(/|$)" || !second.Regex || second.Prefix || second.Risk != "strict" {
		t.Fatalf("second risk rule = %+v", second)
	}
}
