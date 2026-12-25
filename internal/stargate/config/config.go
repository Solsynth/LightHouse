// Package config loads the Stargate TOML configuration with environment
// overrides. The file format follows the house pattern shared by sibling
// services (see ElecPostal's config.example.toml).
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
)

// Config is the root configuration for Stargate.
type Config struct {
	SiteUrl string `toml:"siteUrl"`
	BaseUrl string `toml:"baseUrl"`

	HTTP struct {
		Port string `toml:"port"`
	} `toml:"http"`
	// Web configures hosting of the built SPA (web/dist). The zero value
	// disables static hosting and leaves the server API-only; config.example.toml
	// enables it for the repo layout and the Docker image (/app/web/dist).
	Web struct {
		DistPath string `toml:"distPath"`
		// APIBase is the prefix for every console API call (for example
		// `https://api.solian.app/stargate`). Empty keeps same-origin /api.
		APIBase string `toml:"apiBase"`
	} `toml:"web"`

	// Landing configures cloud-updated startup splash artwork served at
	// GET /api/landing.
	Landing LandingConfig `toml:"landing"`
	GRPC    struct {
		Port     string `toml:"port"`
		UseTLS   bool   `toml:"useTLS"`
		CertFile string `toml:"certFile"`
		KeyFile  string `toml:"keyFile"`
		// ClientCAFile requires outbound fleet gRPC clients to present a
		// certificate signed by this CA. Empty disables client certificates.
		ClientCAFile string `toml:"clientCAFile"`
		// CAFile verifies outbound fleet gRPC servers. Empty keeps skipping
		// validation because fleet certificates are self-signed.
		CAFile string `toml:"caFile"`
		// ClientCertFile and ClientKeyFile identify this service to fleet gRPC
		// servers that enforce mTLS. Both must be set or both left empty.
		ClientCertFile string `toml:"clientCertFile"`
		ClientKeyFile  string `toml:"clientKeyFile"`
	} `toml:"grpc"`

	// Hosted configures SSH-key login for hosted terminal apps.
	Hosted struct {
		// ExchangeToken authorizes ExchangeSSHPublicKeyForSession. The hosted
		// gateway sends it with every exchange; empty disables the RPC so a
		// deployment that does not host apps cannot mint sessions from a
		// public key.
		ExchangeToken string `toml:"exchangeToken"`
	} `toml:"hosted"`

	Database struct {
		DSN string `toml:"dsn"`
	} `toml:"database"`

	Redis struct {
		Addr     string `toml:"addr"`
		Password string `toml:"password"`
		DB       int    `toml:"db"`
	} `toml:"redis"`

	NATS struct {
		Target               string `toml:"target"`
		SessionEventsStream  string `toml:"sessionEventsStream"`
		SessionEventsSubject string `toml:"sessionEventsSubject"`
		WebsocketPushStream  string `toml:"websocketPushStream"`
		WebsocketPushSubject string `toml:"websocketPushSubject"`
	} `toml:"nats"`

	// Discovery registers this instance with Blade's service discovery
	// (DyServiceDiscoveryService gRPC) so Blade's /meta capability
	// aggregator and proxy can resolve and health-check Stargate.
	Discovery struct {
		Enabled      bool   `toml:"enabled"`
		Target       string `toml:"target"` // Blade gRPC endpoint (host:port)
		Service      string `toml:"service"`
		InstanceID   string `toml:"instanceId"`
		HttpEndpoint string `toml:"httpEndpoint"` // absolute URL Blade probes /health on
		GrpcEndpoint string `toml:"grpcEndpoint"` // where Blade fetches capabilities
		LeaseSeconds int    `toml:"leaseSeconds"`
		Weight       int    `toml:"weight"`
	} `toml:"discovery"`

	Auth struct {
		Issuer                   string   `toml:"issuer"`
		ValidIssuers             []string `toml:"validIssuers"`
		Audiences                []string `toml:"audiences"`
		PublicKeyPath            string   `toml:"publicKeyPath"`
		PrivateKeyPath           string   `toml:"privateKeyPath"`
		AccessTokenLifetime      string   `toml:"accessTokenLifetime"`
		RefreshTokenLifetime     string   `toml:"refreshTokenLifetime"`
		RefreshGracePeriod       string   `toml:"refreshGracePeriod"`
		TemporarySessionLifetime string   `toml:"temporarySessionLifetime"`
		CookieDomain             string   `toml:"cookieDomain"`
		CookieSecure             bool     `toml:"cookieSecure"`
		// HandoffClients are the apps this deployment hands a session to with a
		// single-use code. They exist because a cookie cannot cross registrable
		// domains: an app on one of their hosts is signed in by the code flow
		// instead. See internal/httpserver/authctl/handoff.go.
		HandoffClients []HandoffClient `toml:"handoffClients"`
		HandoffCodeTTL string          `toml:"handoffCodeTTL"`

		// Provider selects the credential source: "database" (default) or
		// "single-user" (stateless config identity, no account row).
		Provider   string             `toml:"provider"`
		SingleUser SingleUserProvider `toml:"singleUser"`
	} `toml:"auth"`

	OidcProvider struct {
		IssuerUri                 string        `toml:"issuerUri"`
		PublicKeyPath             string        `toml:"publicKeyPath"`
		PrivateKeyPath            string        `toml:"privateKeyPath"`
		AccessTokenLifetime       string        `toml:"accessTokenLifetime"`
		RefreshTokenLifetime      string        `toml:"refreshTokenLifetime"`
		AuthorizationCodeLifetime string        `toml:"authorizationCodeLifetime"`
		RequireHttpsMetadata      bool          `toml:"requireHttpsMetadata"`
		Clients                   []OAuthClient `toml:"clients"`
	} `toml:"oidcProvider"`

	Captcha CaptchaConfig `toml:"captcha"`

	WebAuthn struct {
		RpId           string   `toml:"rpId"`
		RpName         string   `toml:"rpName"`
		RelatedOrigins []string `toml:"relatedOrigins"`
	} `toml:"webauthn"`

	// AccountActivation mirrors Passport's AccountActivation settings. Entry
	// tests (exam logic) stay in Passport, so Stargate only needs to know
	// whether tests are required to defer activation to Passport — the exam
	// evaluation itself never runs here.
	AccountActivation struct {
		TestsEnabled     bool     `toml:"testsEnabled"`
		RequiredTestKeys []string `toml:"requiredTestKeys"`
	} `toml:"accountActivation"`

	GeoIP struct {
		DatabasePath string `toml:"databasePath"`
	} `toml:"geoip"`

	Services struct {
		Drive   ServiceTarget `toml:"drive"`
		Wallet  ServiceTarget `toml:"wallet"`
		Pass    ServiceTarget `toml:"pass"`
		Blade   ServiceTarget `toml:"blade"`
		Ring    ServiceTarget `toml:"ring"`
		Develop ServiceTarget `toml:"develop"`
		Pulsar  ServiceTarget `toml:"pulsar"`
		Persona ServiceTarget `toml:"persona"`
	} `toml:"services"`

	Oidc struct {
		Google    GoogleClient    `toml:"google"`
		Apple     AppleClient     `toml:"apple"`
		Microsoft MicrosoftClient `toml:"microsoft"`
		Steam     SteamClient     `toml:"steam"`
		Discord   DiscordClient   `toml:"discord"`
		GitHub    GitHubClient    `toml:"github"`
		Afdian    AfdianClient    `toml:"afdian"`
		Twitter   TwitterClient   `toml:"twitter"`
		LastFm    LastFmClient    `toml:"lastfm"`
		Bangumi   BangumiClient   `toml:"bangumi"`
	} `toml:"oidc"`

	Security SecurityConfig `toml:"security"`

	// SecurityTxt is the contact block of the RFC 9116
	// /.well-known/security.txt the HTTP layer serves.
	SecurityTxt struct {
		Contact string `toml:"contact"`
	} `toml:"securityTxt"`

	// Modules selects the compiled-in modules. An empty Enabled list means
	// "every module whose DefaultEnabled is true". Disabled wins over
	// Enabled; required modules reject a disable.
	Modules struct {
		Enabled  []string                  `toml:"enabled"`
		Disabled []string                  `toml:"disabled"`
		Settings map[string]map[string]any `toml:"settings"`
	} `toml:"modules"`

	// Ports selects a provider by module ID when more than one enabled
	// module provides the same port. Example:
	//   nfcTokens = "app.solian.id.nfc"
	Ports map[string]string `toml:"ports"`
}

// ClientFiles returns the outbound gRPC TLS material from the [grpc] section:
// CAFile as the server trust anchor, ClientCertFile and ClientKeyFile as the
// identity presented to fleet servers that enforce mTLS.
func (c *Config) ClientFiles() grpctls.Files {
	if c == nil {
		return grpctls.Files{}
	}
	return grpctls.Files{
		CAFile:   c.GRPC.CAFile,
		CertFile: c.GRPC.ClientCertFile,
		KeyFile:  c.GRPC.ClientKeyFile,
	}
}

// HandoffClient is a first-party app this deployment will hand a session to.
//
// Hand-offs exist for apps Stargate cannot share a cookie with: a cookie has
// one Domain attribute and a browser refuses one that does not match the
// request host, so an app on another registrable domain (dx.solsynth.dev
// against id.solian.app) is signed in by a single-use code instead. An app on
// the same cookie domain needs no entry here — it just shares the session.
type HandoffClient struct {
	// Id identifies the app on the wire and binds a code to it.
	Id string `toml:"id"`
	// Secret is the shared secret a confidential client proves itself with at
	// redeem time. Empty makes it a public client, which must use PKCE.
	Secret string `toml:"secret"`
	// RedirectHosts are the hosts this app may receive a session on. Each
	// entry also covers its subdomains, so "solsynth.dev" admits
	// dx.solsynth.dev without listing it.
	RedirectHosts []string `toml:"redirectHosts"`
}

// IsPublic reports whether the client has no secret and must use PKCE.
func (c HandoffClient) IsPublic() bool {
	return strings.TrimSpace(c.Secret) == ""
}

// FindHandoffClient finds a configured hand-off client by its ID.
func (c *Config) FindHandoffClient(id string) *HandoffClient {
	if c == nil || id == "" {
		return nil
	}
	for i := range c.Auth.HandoffClients {
		if c.Auth.HandoffClients[i].Id == id {
			return &c.Auth.HandoffClients[i]
		}
	}
	return nil
}

// HandoffCodeLifetime parses the configured code lifetime. Zero means the
// SDK's default one-minute window.
func (c *Config) HandoffCodeLifetime() time.Duration {
	if c == nil || strings.TrimSpace(c.Auth.HandoffCodeTTL) == "" {
		return 0
	}
	parsed, err := time.ParseDuration(c.Auth.HandoffCodeTTL)
	if err != nil {
		return 0
	}
	return parsed
}

// DefaultSecurityContact is the vulnerability-disclosure contact used when
// [securityTxt] contact is unset.
const DefaultSecurityContact = "mailto:security@solsynth.dev"

// SecurityContact returns the configured security.txt contact, falling back to
// DefaultSecurityContact.
func (c *Config) SecurityContact() string {
	if c == nil || strings.TrimSpace(c.SecurityTxt.Contact) == "" {
		return DefaultSecurityContact
	}
	return strings.TrimSpace(c.SecurityTxt.Contact)
}

// SecurityConfig controls fail2ban, challenge risk escalation, and trusted
// session thresholds. The defaults are production-shaped so a missing
// [security] section never weakens the deployment.
type SecurityConfig struct {
	Fail2banMaxFails int    `toml:"fail2banMaxFails"`
	Fail2banWindow   string `toml:"fail2banWindow"`
	Fail2banBlockFor string `toml:"fail2banBlockFor"`
	// Fail2banDeclineMax is how many declined challenges (declined by a
	// trusted session) the requesting IP may accumulate within Fail2banWindow
	// before it is blocked for Fail2banBlockFor. Declines are counted against
	// the IP that started the login, not the one that declined it. "0"
	// disables the tracking.
	Fail2banDeclineMax         int `toml:"fail2banDeclineMax"`
	ChallengeFailEscalateAfter int `toml:"challengeFailEscalateAfter"`
	// MaxChallengesPerIp caps how many new challenges a single IP may create
	// within ChallengeWindow before it is rate limited. A challenge that
	// completes into a session releases its slot, so successful logins never
	// count against the quota. "0" disables the quota.
	MaxChallengesPerIp int    `toml:"maxChallengesPerIp"`
	ChallengeWindow    string `toml:"challengeWindow"`
	// MaxChallengeAttempts caps how many failed credential submissions a
	// single challenge accepts before further verification is refused with
	// 429 (the IP-failure fail2ban block normally trips first). "0" disables
	// the cap.
	MaxChallengeAttempts int `toml:"maxChallengeAttempts"`
	// RecoveryMaxAttempts caps how many failed recovery-code redemptions a
	// single account accepts within Fail2banWindow before further attempts
	// are refused with 429. Recovery disables the account's other factors on
	// success, so it must not be an unthrottled oracle. "0" disables the cap.
	RecoveryMaxAttempts int `toml:"recoveryMaxAttempts"`
	// NfcScanPerMinute caps anonymous SUN scans per IP per minute. Each scan
	// decrypts with every encrypted tag's key, so it must not be free. "0"
	// disables the cap.
	NfcScanPerMinute int `toml:"nfcScanPerMinute"`
	// TrustedProxyHops is how many reverse proxies in front of Stargate
	// append to X-Forwarded-For. The client IP is read that many entries from
	// the right, so a client-supplied leftmost entry can never choose the
	// address the rate limiter sees. Defaults to 1 (one trusted edge proxy,
	// e.g. Blade).
	TrustedProxyHops int `toml:"trustedProxyHops"`
	// RecentLoginGrace is how long a completed login from the same client
	// user agent suppresses the IP-novelty risk terms of the next challenge
	// (see hint in config.example.toml). "0" disables the suppression.
	RecentLoginGrace     string `toml:"recentLoginGrace"`
	TrustedSessionMaxGap string `toml:"trustedSessionMaxGap"`
	// SudoModeLifetime is how long an elevation ("sudo") grant lasts once a
	// session completes an elevation challenge. Defaults to "5m".
	SudoModeLifetime string `toml:"sudoModeLifetime"`
	// SudoChallengeLifetime is how long an elevation challenge (and its
	// emailed fallback code) stays valid. Defaults to "10m".
	SudoChallengeLifetime string `toml:"sudoChallengeLifetime"`
}

// Fail2banWindowDuration parses the fail2ban counting window.
func (s SecurityConfig) Fail2banWindowDuration() time.Duration {
	if d, err := time.ParseDuration(s.Fail2banWindow); err == nil && d > 0 {
		return d
	}
	return 15 * time.Minute
}

// Fail2banBlockForDuration parses the fail2ban block duration.
func (s SecurityConfig) Fail2banBlockForDuration() time.Duration {
	if d, err := time.ParseDuration(s.Fail2banBlockFor); err == nil && d > 0 {
		return d
	}
	return 30 * time.Minute
}

// ChallengeWindowDuration parses the new-challenge quota window.
func (s SecurityConfig) ChallengeWindowDuration() time.Duration {
	if d, err := time.ParseDuration(s.ChallengeWindow); err == nil && d > 0 {
		return d
	}
	return time.Hour
}

// RecentLoginGraceDuration parses the window in which a completed login from
// the same client user agent suppresses the IP-novelty risk terms. A missing
// or unparsable value falls back to 30 minutes; "0" disables the suppression.
func (s SecurityConfig) RecentLoginGraceDuration() time.Duration {
	if s.RecentLoginGrace == "" {
		return 30 * time.Minute
	}
	if d, err := time.ParseDuration(s.RecentLoginGrace); err == nil && d >= 0 {
		return d
	}
	return 30 * time.Minute
}

// TrustedSessionMaxGapDuration parses the maximum time since last granted
// activity for a session to be considered trusted.
func (s SecurityConfig) TrustedSessionMaxGapDuration() time.Duration {
	if d, err := time.ParseDuration(s.TrustedSessionMaxGap); err == nil && d > 0 {
		return d
	}
	return 720 * time.Hour // 30 days
}

// SudoModeLifetimeDuration parses how long an elevation grant lasts. A
// missing/invalid value falls back to 5 minutes.
func (s SecurityConfig) SudoModeLifetimeDuration() time.Duration {
	if d, err := time.ParseDuration(s.SudoModeLifetime); err == nil && d > 0 {
		return d
	}
	return 5 * time.Minute
}

// SudoChallengeLifetimeDuration parses how long an elevation challenge (and
// its emailed fallback code) stays valid. A missing/invalid value falls back
// to 10 minutes.
func (s SecurityConfig) SudoChallengeLifetimeDuration() time.Duration {
	if d, err := time.ParseDuration(s.SudoChallengeLifetime); err == nil && d > 0 {
		return d
	}
	return 10 * time.Minute
}

type ServiceTarget struct {
	GRPC string `toml:"grpc"`
}

// Enabled reports whether an outbound service target was configured.
func (s ServiceTarget) Enabled() bool {
	return strings.TrimSpace(s.GRPC) != ""
}

// OAuthClient configures a custom OAuth/OIDC client without requiring
// DysonNetwork.Develop. IDs and secrets are deployment-owned values.
type OAuthClient struct {
	Id                string   `toml:"id"`
	Slug              string   `toml:"slug"`
	Name              string   `toml:"name"`
	ClientSecret      string   `toml:"clientSecret"`
	Status            int      `toml:"status"`
	HomeUri           string   `toml:"homeUri"`
	PolicyUri         string   `toml:"policyUri"`
	TermsOfServiceUri string   `toml:"termsOfServiceUri"`
	RedirectUris      []string `toml:"redirectUris"`
	AllowedScopes     []string `toml:"allowedScopes"`
	IsPublicClient    bool     `toml:"isPublicClient"`
}

// FindLocalOAuthClient finds a configured client by its ID or slug.
func (c *Config) FindLocalOAuthClient(identifier string) *OAuthClient {
	if c == nil || identifier == "" {
		return nil
	}
	for i := range c.OidcProvider.Clients {
		client := &c.OidcProvider.Clients[i]
		if client.Id == identifier || client.Slug == identifier {
			return client
		}
	}
	return nil
}

// FindLocalOAuthClientByID finds a configured client by its stable ID.
func (c *Config) FindLocalOAuthClientByID(id string) *OAuthClient {
	if c == nil || id == "" {
		return nil
	}
	for i := range c.OidcProvider.Clients {
		client := &c.OidcProvider.Clients[i]
		if client.Id == id {
			return client
		}
	}
	return nil
}

type GoogleClient struct {
	ClientId     string `toml:"clientId"`
	ClientSecret string `toml:"clientSecret"`
}

type AppleClient struct {
	ClientId       string `toml:"clientId"`
	TeamId         string `toml:"teamId"`
	KeyId          string `toml:"keyId"`
	PrivateKeyPath string `toml:"privateKeyPath"`
}

type MicrosoftClient struct {
	ClientId          string `toml:"clientId"`
	ClientSecret      string `toml:"clientSecret"`
	DiscoveryEndpoint string `toml:"discoveryEndpoint"`
}

type SteamClient struct {
	APIKey string `toml:"apiKey"`
}

type DiscordClient struct {
	ClientId     string `toml:"clientId"`
	ClientSecret string `toml:"clientSecret"`
}

type GitHubClient struct {
	ClientId     string `toml:"clientId"`
	ClientSecret string `toml:"clientSecret"`
}

type AfdianClient struct {
	ClientId     string `toml:"clientId"`
	ClientSecret string `toml:"clientSecret"`
}

type TwitterClient struct {
	ClientId     string `toml:"clientId"`
	ClientSecret string `toml:"clientSecret"`
}

// LastFmClient configures the Last.fm web-application API account. Last.fm has
// no OAuth2 client registration: the API key is the 32-character public
// identifier and the shared secret signs every call. The callback URL must be
// registered on the Last.fm API account page and match
// {SiteUrl}/auth/callback/lastfm.
type LastFmClient struct {
	ApiKey    string `toml:"apiKey"`
	ApiSecret string `toml:"apiSecret"`
}

// BangumiClient configures the bgm.tv OAuth2 application. The callback is
// {SiteUrl}/auth/callback/bangumi. Endpoint overrides exist for mirrors and
// tests; empty values select the public bgm.tv hosts.
type BangumiClient struct {
	ClientId     string `toml:"clientId"`
	ClientSecret string `toml:"clientSecret"`
	AuthorizeUrl string `toml:"authorizeUrl"`
	TokenUrl     string `toml:"tokenUrl"`
	ApiBaseUrl   string `toml:"apiBaseUrl"`
	UserAgent    string `toml:"userAgent"`
}

// Default returns a config with production-shaped defaults so a missing
// optional section never zeroes a critical value.
func Default() *Config {
	cfg := &Config{}
	cfg.SiteUrl = "http://localhost:3000"
	cfg.BaseUrl = "http://localhost:5011"
	cfg.HTTP.Port = "8080"
	cfg.Web.APIBase = "https://api.solian.app/stargate"
	cfg.GRPC.Port = "9090"
	cfg.Auth.Issuer = "solar-network"
	cfg.Auth.Provider = "database"
	cfg.Auth.ValidIssuers = []string{"solar-network", "https://nt.solian.app"}
	cfg.Auth.Audiences = []string{"http://localhost:5071", "https://localhost:7099"}
	cfg.Auth.AccessTokenLifetime = "5m"
	cfg.Auth.RefreshTokenLifetime = "720h"
	cfg.Auth.RefreshGracePeriod = "60s"
	cfg.Auth.TemporarySessionLifetime = "15m"
	cfg.Auth.CookieDomain = "localhost"
	cfg.OidcProvider.IssuerUri = "https://nt.solian.app"
	cfg.OidcProvider.AccessTokenLifetime = "5m"
	cfg.OidcProvider.RefreshTokenLifetime = "720h"
	cfg.OidcProvider.AuthorizationCodeLifetime = "30m"
	cfg.OidcProvider.RequireHttpsMetadata = true
	cfg.Captcha.Provider = "cloudflare"
	cfg.Captcha.Prefer = "pow"
	cfg.WebAuthn.RpId = "localhost"
	cfg.WebAuthn.RpName = "Solar Network"
	// The WebAuthn origins the shipped setup serves: the Vite dev server
	// (:5173, see README), the legacy SiteUrl dev port, and the SPA Stargate
	// hosts itself on HTTP.Port.
	cfg.WebAuthn.RelatedOrigins = []string{
		"http://localhost:3000",
		"http://localhost:5173",
		"http://localhost:8080",
	}
	cfg.NATS.SessionEventsStream = "auth_session_events"
	cfg.NATS.SessionEventsSubject = "auth.session.revoked"
	cfg.NATS.WebsocketPushStream = "websocket_push"
	// The C# RemoteWebSocketService, Metoer and Blade's gateway all use the
	// underscore subject. A dotted one ("websocket.push") lives in a different
	// token space, so the gateway never saw Stargate's pushes.
	cfg.NATS.WebsocketPushSubject = "websocket_push"
	cfg.Discovery.Service = "stargate"
	cfg.Discovery.LeaseSeconds = 30
	cfg.Discovery.Weight = 1
	cfg.Security.Fail2banMaxFails = 5
	cfg.Security.Fail2banWindow = "15m"
	cfg.Security.Fail2banBlockFor = "30m"
	cfg.Security.Fail2banDeclineMax = 3
	cfg.Security.ChallengeFailEscalateAfter = 2
	cfg.Security.MaxChallengesPerIp = 3
	cfg.Security.ChallengeWindow = "1h"
	cfg.Security.MaxChallengeAttempts = 5
	cfg.Security.RecoveryMaxAttempts = 5
	cfg.Security.NfcScanPerMinute = 30
	cfg.Security.TrustedProxyHops = 1
	cfg.Security.RecentLoginGrace = "30m"
	cfg.Security.TrustedSessionMaxGap = "720h"
	cfg.Security.SudoModeLifetime = "5m"
	cfg.Security.SudoChallengeLifetime = "10m"
	return cfg
}

// Load reads the TOML file at path (default config.example.toml) and applies
// STARGATE_* environment overrides. Overrides use double-underscore nesting,
// e.g. STARGATE_DATABASE__DSN, STARGATE_AUTH__ISSUER.
func Load(path string) (*Config, error) {
	if path == "" {
		path = os.Getenv("CONFIG_PATH")
	}
	if path == "" {
		path = "config.example.toml"
	}
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
	} else if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	applyEnvOverrides(cfg)
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	// Each override maps to the TOML field; keep this list explicit.
	setStr("STARGATE_SITE_URL", &cfg.SiteUrl)
	setStr("STARGATE_BASE_URL", &cfg.BaseUrl)
	setStr("STARGATE_HTTP_PORT", &cfg.HTTP.Port)
	setStr("STARGATE_WEB_DISTPATH", &cfg.Web.DistPath)
	setStr("STARGATE_WEB_APIBASE", &cfg.Web.APIBase)
	setStr("STARGATE_GRPC_PORT", &cfg.GRPC.Port)
	setStr("STARGATE_DATABASE__DSN", &cfg.Database.DSN)
	setStr("STARGATE_REDIS_ADDR", &cfg.Redis.Addr)
	setStr("STARGATE_REDIS_PASSWORD", &cfg.Redis.Password)
	setStr("STARGATE_NATS_TARGET", &cfg.NATS.Target)
	setStr("STARGATE_AUTH_ISSUER", &cfg.Auth.Issuer)
	setStr("STARGATE_AUTH_PROVIDER", &cfg.Auth.Provider)
	setStr("STARGATE_AUTH_SINGLEUSER_ID", &cfg.Auth.SingleUser.ID)
	setStr("STARGATE_AUTH_SINGLEUSER_USERNAME", &cfg.Auth.SingleUser.Username)
	setStr("STARGATE_AUTH_SINGLEUSER_PASSWORDHASH", &cfg.Auth.SingleUser.PasswordHash)
	setStr("STARGATE_AUTH_SINGLEUSER_DISPLAYNAME", &cfg.Auth.SingleUser.DisplayName)
	setBool("STARGATE_AUTH_SINGLEUSER_SUPERUSER", &cfg.Auth.SingleUser.Superuser)
	setBool("STARGATE_AUTH_SINGLEUSER_ALLOWREFRESH", &cfg.Auth.SingleUser.AllowRefresh)
	setStr("STARGATE_AUTH_PUBLIC_KEY", &cfg.Auth.PublicKeyPath)
	setStr("STARGATE_AUTH_PRIVATE_KEY", &cfg.Auth.PrivateKeyPath)
	setStr("STARGATE_AUTH_ACCESS_TOKEN_LIFETIME", &cfg.Auth.AccessTokenLifetime)
	setStr("STARGATE_AUTH_REFRESH_TOKEN_LIFETIME", &cfg.Auth.RefreshTokenLifetime)
	setStr("STARGATE_AUTH_REFRESH_GRACE_PERIOD", &cfg.Auth.RefreshGracePeriod)
	setStr("STARGATE_AUTH_TEMPORARY_SESSION_LIFETIME", &cfg.Auth.TemporarySessionLifetime)
	setStr("STARGATE_AUTH_HANDOFF_CODE_TTL", &cfg.Auth.HandoffCodeTTL)
	setStr("STARGATE_OIDC_PROVIDER_ISSUER", &cfg.OidcProvider.IssuerUri)
	setStr("STARGATE_OIDC_TWITTER_CLIENT_ID", &cfg.Oidc.Twitter.ClientId)
	setStr("STARGATE_OIDC_TWITTER_CLIENT_SECRET", &cfg.Oidc.Twitter.ClientSecret)
	setStr("STARGATE_OIDC_LASTFM_API_KEY", &cfg.Oidc.LastFm.ApiKey)
	setStr("STARGATE_OIDC_LASTFM_API_SECRET", &cfg.Oidc.LastFm.ApiSecret)
	setStr("STARGATE_OIDC_BANGUMI_CLIENT_ID", &cfg.Oidc.Bangumi.ClientId)
	setStr("STARGATE_OIDC_BANGUMI_CLIENT_SECRET", &cfg.Oidc.Bangumi.ClientSecret)
	setStr("STARGATE_OIDC_BANGUMI_AUTHORIZE_URL", &cfg.Oidc.Bangumi.AuthorizeUrl)
	setStr("STARGATE_OIDC_BANGUMI_TOKEN_URL", &cfg.Oidc.Bangumi.TokenUrl)
	setStr("STARGATE_OIDC_BANGUMI_API_BASE_URL", &cfg.Oidc.Bangumi.ApiBaseUrl)
	setStr("STARGATE_OIDC_BANGUMI_USER_AGENT", &cfg.Oidc.Bangumi.UserAgent)
	setStr("STARGATE_SERVICES_DRIVE__GRPC", &cfg.Services.Drive.GRPC)
	setStr("STARGATE_SERVICES_WALLET__GRPC", &cfg.Services.Wallet.GRPC)
	setStr("STARGATE_SERVICES_PASS__GRPC", &cfg.Services.Pass.GRPC)
	setStr("STARGATE_SERVICES_BLADE__GRPC", &cfg.Services.Blade.GRPC)
	setStr("STARGATE_SERVICES_RING__GRPC", &cfg.Services.Ring.GRPC)
	setStr("STARGATE_SERVICES_DEVELOP__GRPC", &cfg.Services.Develop.GRPC)
	setStr("STARGATE_SERVICES_PULSAR__GRPC", &cfg.Services.Pulsar.GRPC)
	setStr("STARGATE_SERVICES_PERSONA__GRPC", &cfg.Services.Persona.GRPC)
	setStr("STARGATE_CAPTCHA_PROVIDER", &cfg.Captcha.Provider)
	setStr("STARGATE_CAPTCHA_APIKEY", &cfg.Captcha.APIKey)
	setStr("STARGATE_CAPTCHA_APISECRET", &cfg.Captcha.APISecret)
	setStr("STARGATE_CAPTCHA_PREFER", &cfg.Captcha.Prefer)
	setStr("STARGATE_CAPTCHA_TOKENLIFETIME", &cfg.Captcha.TokenLifetime)
	setBool("STARGATE_CAPTCHA_SKIP", &cfg.Captcha.Skip)
	setBool("STARGATE_CAPTCHA_ALLOWDISABLED", &cfg.Captcha.AllowDisabled)
	setStr("STARGATE_CAPTCHA_POW_ENDPOINT", &cfg.Captcha.Pow.Endpoint)
	setStr("STARGATE_CAPTCHA_POW_BASEURL", &cfg.Captcha.Pow.BaseURL)
	setStr("STARGATE_CAPTCHA_POW_SITEKEY", &cfg.Captcha.Pow.SiteKey)
	setStr("STARGATE_CAPTCHA_POW_SECRET", &cfg.Captcha.Pow.Secret)
	setStr("STARGATE_CAPTCHA_POW_SCRIPTURL", &cfg.Captcha.Pow.ScriptURL)
	setBool("STARGATE_ACCOUNT_ACTIVATION__TESTS_ENABLED", &cfg.AccountActivation.TestsEnabled)
	setBool("STARGATE_DISCOVERY_ENABLED", &cfg.Discovery.Enabled)
	setStr("STARGATE_DISCOVERY_TARGET", &cfg.Discovery.Target)
	setStr("STARGATE_DISCOVERY_SERVICE", &cfg.Discovery.Service)
	setStr("STARGATE_DISCOVERY_INSTANCE_ID", &cfg.Discovery.InstanceID)
	setStr("STARGATE_DISCOVERY_HTTP_ENDPOINT", &cfg.Discovery.HttpEndpoint)
	setStr("STARGATE_DISCOVERY_GRPC_ENDPOINT", &cfg.Discovery.GrpcEndpoint)
	setInt("STARGATE_SECURITY_FAIL2BANMAXFAILS", &cfg.Security.Fail2banMaxFails)
	setStr("STARGATE_SECURITY_FAIL2BANWINDOW", &cfg.Security.Fail2banWindow)
	setStr("STARGATE_SECURITY_FAIL2BANBLOCKFOR", &cfg.Security.Fail2banBlockFor)
	setInt("STARGATE_SECURITY_FAIL2BANDECLINEMAX", &cfg.Security.Fail2banDeclineMax)
	setInt("STARGATE_SECURITY_CHALLENGEFAILESCALATEAFTER", &cfg.Security.ChallengeFailEscalateAfter)
	setInt("STARGATE_SECURITY_MAXCHALLENGESPERIP", &cfg.Security.MaxChallengesPerIp)
	setInt("STARGATE_SECURITY_MAXCHALLENGEATTEMPTS", &cfg.Security.MaxChallengeAttempts)
	setInt("STARGATE_SECURITY_RECOVERYMAXATTEMPTS", &cfg.Security.RecoveryMaxAttempts)
	setInt("STARGATE_SECURITY_NFCSCANPERMINUTE", &cfg.Security.NfcScanPerMinute)
	setInt("STARGATE_SECURITY_TRUSTEDPROXYHOPS", &cfg.Security.TrustedProxyHops)
	setStr("STARGATE_SECURITY_CHALLENGEWINDOW", &cfg.Security.ChallengeWindow)
	setStr("STARGATE_SECURITY_TRUSTEDSESSIONMAXGAP", &cfg.Security.TrustedSessionMaxGap)
	setStr("STARGATE_SECURITY_RECENTLOGINGRACE", &cfg.Security.RecentLoginGrace)
	setStr("STARGATE_SECURITY_SUDOMODELIFETIME", &cfg.Security.SudoModeLifetime)
	setStr("STARGATE_SECURITY_SUDOCHALLENGELIFETIME", &cfg.Security.SudoChallengeLifetime)
	setStr("STARGATE_WEBAUTHN_RPID", &cfg.WebAuthn.RpId)
	setStr("STARGATE_WEBAUTHN_RPNAME", &cfg.WebAuthn.RpName)
	setList("STARGATE_WEBAUTHN_RELATEDORIGINS", &cfg.WebAuthn.RelatedOrigins)
	setList("STARGATE_MODULES_ENABLED", &cfg.Modules.Enabled)
	setList("STARGATE_MODULES_DISABLED", &cfg.Modules.Disabled)
}

// setList parses a comma-separated environment override into a string slice.
func setList(key string, dst *[]string) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	*dst = out
}

func setStr(key string, dst *string) {
	if v := os.Getenv(key); v != "" {
		*dst = v
	}
}

func setBool(key string, dst *bool) {
	if v := os.Getenv(key); v != "" {
		*dst = v == "true" || v == "1"
	}
}

func setInt(key string, dst *int) {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
		}
	}
}

// AccessTokenLifetime parses the configured access-token lifetime.
func (c *Config) AccessTokenLifetime() time.Duration {
	if d, err := time.ParseDuration(c.Auth.AccessTokenLifetime); err == nil && d > 0 {
		return d
	}
	return time.Hour
}

// RefreshTokenLifetime parses the configured refresh-token lifetime.
func (c *Config) RefreshTokenLifetime() time.Duration {
	if d, err := time.ParseDuration(c.Auth.RefreshTokenLifetime); err == nil && d > 0 {
		return d
	}
	return 30 * 24 * time.Hour
}

// RefreshGracePeriod parses how long the immediately previous refresh token
// remains acceptable after a rotation. A zero/negative/invalid value disables
// the window (a replayed previous token is rejected immediately).
func (c *Config) RefreshGracePeriod() time.Duration {
	if d, err := time.ParseDuration(c.Auth.RefreshGracePeriod); err == nil && d > 0 {
		return d
	}
	return 0
}

// TemporarySessionLifetime parses the configured lifetime for temporary login sessions.
func (c *Config) TemporarySessionLifetime() time.Duration {
	if c != nil {
		if d, err := time.ParseDuration(c.Auth.TemporarySessionLifetime); err == nil && d > 0 {
			return d
		}
	}
	return 15 * time.Minute
}

// CaptchaEnabled reports whether at least one usable captcha verifier is
// configured (the Cap proof-of-work provider or a puzzle provider). Skip and
// incomplete credentials both mean the verifier is unusable, i.e. captcha
// tokens cannot be checked. Callers must not treat that as "verification
// passed": see CaptchaRequired and AuthService.ValidateCaptcha.
func (c *Config) CaptchaEnabled() bool {
	if c == nil || c.Captcha.Skip {
		return false
	}
	if c.Captcha.Pow.Configured() {
		return true
	}
	for _, provider := range c.Captcha.PuzzleProviders() {
		if provider.Configured() {
			return true
		}
	}
	return false
}

// CaptchaRequired reports a misconfiguration: captcha-gated flows exist (they
// always do — account creation, the password-reset request and
// /auth/captcha/verify) but no verifier is usable and the deployment did not
// explicitly opt out with [captcha] allow_disabled = true. Callers must fail
// closed while this is true.
func (c *Config) CaptchaRequired() bool {
	if c == nil {
		return true
	}
	return !c.CaptchaEnabled() && !c.Captcha.AllowDisabled
}

// CaptchaConfig configures Stargate's captcha gateway. The gateway can hold
// several providers at once: a self-hosted Cap (trycap.dev) proof-of-work
// provider and one or more puzzle providers (Turnstile, hCaptcha, reCAPTCHA).
// Proof of work is the default choice; clients on low-end devices may ask the
// gateway for a puzzle provider instead.
type CaptchaConfig struct {
	// Provider, APIKey and APISecret are the single-provider puzzle fields kept
	// for configuration compatibility. Provider also names the default puzzle
	// provider when several are configured.
	Provider  string `toml:"provider"`
	APIKey    string `toml:"apiKey"`
	APISecret string `toml:"apiSecret"`
	Skip      bool   `toml:"skip"`
	// Prefer selects the default kind: "pow" (default) or "puzzle".
	Prefer string `toml:"prefer"`
	// TokenLifetime is how long an accepted challenge's unified proof token
	// (JWT) stays valid. Empty uses the 10-minute default.
	TokenLifetime string `toml:"tokenLifetime"`
	// Pow configures the Cap proof-of-work provider.
	Pow CaptchaPowConfig `toml:"pow"`
	// Puzzle lists additional puzzle providers, e.g.
	// [[captcha.puzzle]] provider = "cloudflare" siteKey = "..." secret = "...".
	Puzzle []CaptchaPuzzleConfig `toml:"puzzle"`
	// AllowDisabled is the explicit opt-out from captcha verification.
	// Stargate has captcha-gated flows (account creation, password reset
	// request, /auth/captcha/verify), so a deployment without a working
	// verifier must acknowledge that by setting allow_disabled = true;
	// otherwise the configuration is rejected at startup (see Validate).
	AllowDisabled bool `toml:"allow_disabled"`
}

// CaptchaPowConfig configures the self-hosted Cap (trycap.dev) proof-of-work
// provider. Endpoint is the widget endpoint capd serves for one site key,
// e.g. https://cap.example.com/<site-key>/; BaseURL and SiteKey are an
// alternative way to build the same URL. Secret is the site key's sk- secret.
// ScriptURL optionally points at a self-hosted cap-widget build.
type CaptchaPowConfig struct {
	Endpoint  string `toml:"endpoint"`
	BaseURL   string `toml:"baseUrl"`
	SiteKey   string `toml:"siteKey"`
	Secret    string `toml:"secret"`
	ScriptURL string `toml:"scriptUrl"`
}

// CaptchaPuzzleConfig configures one puzzle provider. Provider accepts
// cloudflare/turnstile, hcaptcha, and google/recaptcha. SiteKey/APIKey and
// Secret/APISecret are aliases so existing single-provider configurations
// translate without a rename.
type CaptchaPuzzleConfig struct {
	Provider  string `toml:"provider"`
	SiteKey   string `toml:"siteKey"`
	APIKey    string `toml:"apiKey"`
	Secret    string `toml:"secret"`
	APISecret string `toml:"apiSecret"`
}

// URL returns the effective widget endpoint with a trailing slash, or "" when
// neither Endpoint nor BaseURL+SiteKey is configured.
func (p CaptchaPowConfig) URL() string {
	endpoint := strings.TrimSpace(p.Endpoint)
	if endpoint == "" {
		base := strings.TrimSpace(p.BaseURL)
		siteKey := strings.TrimSpace(p.SiteKey)
		if base != "" && siteKey != "" {
			endpoint = strings.TrimRight(base, "/") + "/" + url.PathEscape(siteKey) + "/"
		}
	}
	if endpoint == "" {
		return ""
	}
	if !strings.HasSuffix(endpoint, "/") {
		endpoint += "/"
	}
	return endpoint
}

// Configured reports whether the Cap provider has both a widget endpoint and
// its verification secret.
func (p CaptchaPowConfig) Configured() bool {
	return p.URL() != "" && strings.TrimSpace(p.Secret) != ""
}

// PublicKey returns the browser-facing site key.
func (p CaptchaPuzzleConfig) PublicKey() string {
	if key := strings.TrimSpace(p.SiteKey); key != "" {
		return key
	}
	return strings.TrimSpace(p.APIKey)
}

// PrivateKey returns the server-side verification secret.
func (p CaptchaPuzzleConfig) PrivateKey() string {
	if secret := strings.TrimSpace(p.Secret); secret != "" {
		return secret
	}
	return strings.TrimSpace(p.APISecret)
}

// Configured reports whether the puzzle provider has a provider name and a
// verification secret.
func (p CaptchaPuzzleConfig) Configured() bool {
	return strings.TrimSpace(p.Provider) != "" && p.PrivateKey() != ""
}

// PuzzleProviders returns every configured puzzle provider candidate in
// deterministic order: the legacy single-provider fields first (when usable),
// then the [[captcha.puzzle]] list. The captcha gateway deduplicates aliases
// and reorders so Provider names the default puzzle provider.
func (c CaptchaConfig) PuzzleProviders() []CaptchaPuzzleConfig {
	out := make([]CaptchaPuzzleConfig, 0, len(c.Puzzle)+1)
	legacy := CaptchaPuzzleConfig{
		Provider:  c.Provider,
		SiteKey:   c.APIKey,
		APISecret: c.APISecret,
	}
	if legacy.Configured() {
		out = append(out, legacy)
	}
	for _, provider := range c.Puzzle {
		if provider.Configured() {
			out = append(out, provider)
		}
	}
	return out
}

// PreferredKind reports the configured default kind ("pow" unless explicitly
// set to "puzzle").
func (c CaptchaConfig) PreferredKind() string {
	if strings.EqualFold(strings.TrimSpace(c.Prefer), "puzzle") {
		return "puzzle"
	}
	return "pow"
}

// CaptchaTokenLifetime parses how long a unified captcha proof token stays
// valid. Unset or malformed values use ten minutes.
func (c *Config) CaptchaTokenLifetime() time.Duration {
	if c != nil {
		if d, err := time.ParseDuration(strings.TrimSpace(c.Captcha.TokenLifetime)); err == nil && d > 0 {
			return d
		}
	}
	return 10 * time.Minute
}

// SingleUserProvider configures the stateless single-user auth provider.
// PasswordHash must be a bcrypt hash (`stargate-hash-password` generates one).
type SingleUserProvider struct {
	ID           string `toml:"id"`
	Username     string `toml:"username"`
	PasswordHash string `toml:"passwordHash"`
	DisplayName  string `toml:"displayName"`
	Superuser    bool   `toml:"superuser"`
	AllowRefresh bool   `toml:"allowRefresh"`
}

// SingleUserEnabled reports whether the config-backed provider is selected.
func (c *Config) SingleUserEnabled() bool {
	return c != nil && strings.EqualFold(strings.TrimSpace(c.Auth.Provider), "single-user")
}

// Validate rejects configurations that must never come up: today that is a
// captcha-gated deployment without a usable verifier and without the explicit
// [captcha] allow_disabled opt-out. Refusing to start beats silently serving
// login, registration and password-reset flows with an unconfigured captcha.
func (c *Config) Validate() error {
	if c.CaptchaRequired() {
		return fmt.Errorf("captcha is not configured: set [captcha.pow] endpoint/secret or [captcha] provider/apiSecret, or opt out explicitly with [captcha] allow_disabled = true")
	}
	if prefer := strings.ToLower(strings.TrimSpace(c.Captcha.Prefer)); prefer != "" && prefer != "pow" && prefer != "puzzle" {
		return fmt.Errorf("[captcha] prefer must be \"pow\" or \"puzzle\"")
	}
	if c.SingleUserEnabled() {
		if strings.TrimSpace(c.Auth.SingleUser.Username) == "" {
			return fmt.Errorf("[auth] provider = single-user requires auth.singleUser.username")
		}
		if strings.TrimSpace(c.Auth.SingleUser.PasswordHash) == "" {
			return fmt.Errorf("[auth] provider = single-user requires auth.singleUser.passwordHash (generate it with stargate-hash-password)")
		}
	}
	// A hand-off client with no hosts could never be handed anything, and a
	// duplicate id would make binding a code ambiguous; both are configuration
	// mistakes that must not survive startup.
	seenHandoffIDs := map[string]bool{}
	for _, client := range c.Auth.HandoffClients {
		if strings.TrimSpace(client.Id) == "" {
			return fmt.Errorf("[auth.handoffClients] every client needs a non-empty id")
		}
		if seenHandoffIDs[client.Id] {
			return fmt.Errorf("[auth.handoffClients] duplicate client id %q", client.Id)
		}
		seenHandoffIDs[client.Id] = true
		if len(client.RedirectHosts) == 0 {
			return fmt.Errorf("[auth.handoffClients] client %q has no redirectHosts, so it can never be handed a session", client.Id)
		}
	}
	if raw := strings.TrimSpace(c.Auth.HandoffCodeTTL); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil {
			return fmt.Errorf("[auth] handoffCodeTTL %q is not a duration", raw)
		}
		if ttl <= 0 {
			return fmt.Errorf("[auth] handoffCodeTTL must be positive")
		}
	}
	if raw := strings.TrimSpace(c.Auth.TemporarySessionLifetime); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil {
			return fmt.Errorf("[auth] temporarySessionLifetime %q is not a duration", raw)
		}
		if ttl <= 0 {
			return fmt.Errorf("[auth] temporarySessionLifetime must be positive")
		}
	}
	for i, asset := range c.Landing.Assets {
		if err := asset.validate(i); err != nil {
			return err
		}
	}
	return nil
}

// LandingConfig configures cloud-updated startup splash artwork.
type LandingConfig struct {
	Assets []LandingAsset `toml:"assets"`
}

// LandingAsset describes a single cloud-updated startup splash image.
// Omit StartsAt and EndsAt for a general (always-active) asset; set either or
// both (RFC3339 timestamps) for a limited-time asset.
type LandingAsset struct {
	ID              string `toml:"id"`
	URL             string `toml:"url"`
	Orientation     string `toml:"orientation"`
	BackgroundColor string `toml:"backgroundColor"`
	StartsAt        string `toml:"startsAt"`
	EndsAt          string `toml:"endsAt"`
}

// NormalizedOrientation returns "landscape" or "vertical" (accepting
// "portrait" as an alias for "vertical"), or "" if unrecognized.
func (a LandingAsset) NormalizedOrientation() string {
	switch strings.ToLower(strings.TrimSpace(a.Orientation)) {
	case "landscape":
		return "landscape"
	case "vertical", "portrait":
		return "vertical"
	default:
		return ""
	}
}

func (a LandingAsset) validate(index int) error {
	rawURL := strings.TrimSpace(a.URL)
	if rawURL == "" {
		return fmt.Errorf("[landing.assets[%d]] url is required", index)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("[landing.assets[%d]] url %q must be an http or https URL", index, rawURL)
	}
	if a.NormalizedOrientation() == "" {
		return fmt.Errorf("[landing.assets[%d]] orientation %q must be \"landscape\" or \"vertical\"", index, a.Orientation)
	}
	if bg := strings.TrimSpace(a.BackgroundColor); bg != "" && !isValidHexColor(bg) {
		return fmt.Errorf("[landing.assets[%d]] backgroundColor %q must be #RRGGBB or #AARRGGBB", index, bg)
	}
	var startsAt, endsAt *time.Time
	if raw := strings.TrimSpace(a.StartsAt); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return fmt.Errorf("[landing.assets[%d]] startsAt %q must be RFC3339", index, raw)
		}
		startsAt = &t
	}
	if raw := strings.TrimSpace(a.EndsAt); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return fmt.Errorf("[landing.assets[%d]] endsAt %q must be RFC3339", index, raw)
		}
		endsAt = &t
	}
	if startsAt != nil && endsAt != nil && endsAt.Before(*startsAt) {
		return fmt.Errorf("[landing.assets[%d]] endsAt must not be before startsAt", index)
	}
	return nil
}

func isValidHexColor(s string) bool {
	if len(s) != 7 && len(s) != 9 {
		return false
	}
	if s[0] != '#' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// WebAuthnOrigins returns the exact origins a WebAuthn ceremony may come from:
// the browser reports one of these as ClientData.origin, and both registration
// and assertion verification compare against the same list.
//
// relatedOrigins is the primary setting. siteUrl, baseUrl and the RP ID's own
// HTTPS origin are unioned in because they name this deployment's own web and
// API origins: the console may be served from either, and native iOS asserts
// from https://<rpId>. Entries are normalized to scheme://host[:port] with
// default ports removed (the browser strips them), and duplicates are dropped.
//
// Native Android apps report an android:apk-key-hash: origin instead, which
// cannot be inferred and must be listed explicitly in relatedOrigins.
func (c *Config) WebAuthnOrigins() []string {
	if c == nil {
		return nil
	}
	candidates := make([]string, 0, len(c.WebAuthn.RelatedOrigins)+3)
	candidates = append(candidates, c.WebAuthn.RelatedOrigins...)
	candidates = append(candidates, c.SiteUrl, c.BaseUrl)
	if rpID := strings.TrimSpace(c.WebAuthn.RpId); rpID != "" {
		candidates = append(candidates, "https://"+rpID)
	}
	origins := make([]string, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		origin, ok := normalizeWebAuthnOrigin(candidate)
		if !ok {
			continue
		}
		if seen[origin] {
			continue
		}
		seen[origin] = true
		origins = append(origins, origin)
	}
	return origins
}

// normalizeWebAuthnOrigin reduces a URL to the origin shape browsers put in
// ClientData: lowercased scheme and host, no path, no default port.
func normalizeWebAuthnOrigin(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	origin := scheme + "://" + host
	if port != "" {
		origin += ":" + port
	}
	return origin, true
}

// TrustedProxyHopCount is the number of trusted reverse proxies in front of
// Stargate, at least 1 (a direct deployment still has its own listener as the
// last hop). It is what middleware.ClientIP indexes X-Forwarded-For by.
func (s SecurityConfig) TrustedProxyHopCount() int {
	if s.TrustedProxyHops < 1 {
		return 1
	}
	return s.TrustedProxyHops
}
