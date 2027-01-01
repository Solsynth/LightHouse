package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	Endpoints   EndpointsConfig   `mapstructure:"endpoints"`
	Services    ServicesConfig    `mapstructure:"services"`
	Cache       CacheConfig       `mapstructure:"cache"`
	Discovery   DiscoveryConfig   `mapstructure:"discovery"`
	NATS        NatsConfig        `mapstructure:"nats"`
	Health      HealthConfig      `mapstructure:"health"`
	Server      ServerConfig      `mapstructure:"server"`
	Proxy       ProxyConfig       `mapstructure:"proxy"`
	GRPC        GrpcServerConfig  `mapstructure:"grpc"`
	WebSocket   WebSocketConfig   `mapstructure:"websocket"`
	Routes      []RouteRule       `mapstructure:"routes"`
	Websites    WebsitesConfig    `mapstructure:"websites"`
	Maintenance MaintenanceConfig `mapstructure:"maintenance"`
	RateLimit   RateLimitConfig   `mapstructure:"rateLimit"`
	SiteURL     string            `mapstructure:"siteUrl"`
	// ConfigHub is the cross-service configuration and secret center. See
	// package internal/gateway/confighub for the storage rules.
	ConfigHub ConfigHubConfig `mapstructure:"configHub"`
}

// ConfigHubConfig declares which named entries DyConfigHubService serves. A
// name absent from Entries is unresolvable; a secret entry with an empty
// value is generated once on first resolve and then stable. Entries are an
// array of tables because viper splits dotted map keys into nested paths,
// which would corrupt names like "edgeWorker.secret".
type ConfigHubConfig struct {
	// Prefix namespaces the entries in Redis; keep it unique per Blade so
	// environments sharing a Redis do not share secrets.
	Prefix string `mapstructure:"prefix"`
	// Entries lists the entry declarations.
	Entries []ConfigHubEntry `mapstructure:"entries"`
}

// ConfigHubEntry is one entry declaration. package internal/gateway/confighub
// holds the resolve rules.
type ConfigHubEntry struct {
	// Name is the entry key, e.g. "edgeWorker.secret". Must not be empty or
	// duplicated.
	Name string `mapstructure:"name"`
	// Secret marks keys and tokens. Empty value + secret generates a 32-byte
	// hex key on first resolve; a set value pins the entry, e.g. to match a
	// key already deployed elsewhere.
	Secret bool `mapstructure:"secret"`
	// Value is the entry's value. Factual entries must set it.
	Value string `mapstructure:"value"`
}

// EntryConfig is the resolved form one entry reaches the store as; the
// confighub store is keyed by name.
type EntryConfig struct {
	Secret bool
	Value  string
}

// ProxyConfig describes the edge in front of the gateway. Blade always rebuilds
// the forwarded headers it sends upstream from the actual connection; the hop
// count tells it how many trusted reverse proxies append to X-Forwarded-For, so
// it can recover the client address instead of the proxy's.
type ProxyConfig struct {
	TrustedProxyHops int `mapstructure:"trustedProxyHops"`
}

type EndpointsConfig struct {
	ServiceNames     []string `mapstructure:"serviceNames"`
	CoreServiceNames []string `mapstructure:"coreServiceNames"`
}

type ServiceEndpoint struct {
	Http string `mapstructure:"http"`
	Grpc string `mapstructure:"grpc"`
}

type ServicesConfig map[string]ServiceEndpoint

type CacheConfig struct {
	Serializer string `mapstructure:"serializer"`
	RedisURL   string `mapstructure:"redisUrl"`
}

// RateLimitConfig drives Blade's edge risk control. Reads use the general
// per-client token bucket; mutations, auth-challenge opens, and factor-code
// requests have stricter policies. Exhausted buckets answer 423 and ask for a
// captcha proof (unified captcha JWT in X-Captcha-Token or CaptchaToken
// cookie). Factor-code requests always require a fresh proof.
type RateLimitConfig struct {
	Enabled             bool   `mapstructure:"enabled"`
	RequestsPerMinute   int    `mapstructure:"requestsPerMinute"`
	BurstAllowance      int    `mapstructure:"burstAllowance"`
	CaptchaGraceSeconds int    `mapstructure:"captchaGraceSeconds"`
	CaptchaJWKSURL      string `mapstructure:"captchaJwksUrl"`
	CaptchaIssuer       string `mapstructure:"captchaIssuer"`
	CaptchaAudience     string `mapstructure:"captchaAudience"`
	CaptchaCookieName   string `mapstructure:"captchaCookieName"`
	// MutationRequestsPerMinute and MutationBurstAllowance govern POST/PUT/
	// PATCH/DELETE traffic, which is riskier than reads.
	MutationRequestsPerMinute int `mapstructure:"mutationRequestsPerMinute"`
	MutationBurstAllowance    int `mapstructure:"mutationBurstAllowance"`
	// ChallengeRequestsPerMinute and ChallengeBurstAllowance govern endpoints
	// that open a login challenge (POST /auth/challenge, QR/passkey starts).
	// Elevation ("sudo") opens are exempt from risk control.
	ChallengeRequestsPerMinute int `mapstructure:"challengeRequestsPerMinute"`
	ChallengeBurstAllowance    int `mapstructure:"challengeBurstAllowance"`
}

// DiscoveryConfig enables Blade's Redis-backed, leased service registry.
// In-network services register over the internal gRPC listener without a
// credential; that listener can be TLS-wrapped with [grpc] useTLS.
// RegistrationToken protects the public relay control plane
// (PUT/DELETE /relays/{id}); it is not used by the gRPC API.
type DiscoveryConfig struct {
	Enabled            bool              `mapstructure:"enabled"`
	Prefix             string            `mapstructure:"prefix"`
	LeaseSeconds       int               `mapstructure:"leaseSeconds"`
	LeaderLeaseSeconds int               `mapstructure:"leaderLeaseSeconds"`
	RegistrationToken  string            `mapstructure:"registrationToken"`
	RelayServiceName   string            `mapstructure:"relayServiceName"`
	Aliases            map[string]string `mapstructure:"aliases"`
}

type NatsConfig struct {
	URL                    string `mapstructure:"url"`
	WebSocketSubjectPrefix string `mapstructure:"websocketSubjectPrefix"`
}

type HealthConfig struct {
	CheckIntervalSeconds int           `mapstructure:"checkIntervalSeconds"`
	CheckTimeout         time.Duration `mapstructure:"-"`
}

type ServerConfig struct {
	Port         string        `mapstructure:"port"`
	ReadTimeout  time.Duration `mapstructure:"readTimeout"`
	WriteTimeout time.Duration `mapstructure:"writeTimeout"`
}

// GrpcServerConfig is the in-network listener that serves the websocket
// gateway and service discovery, plus the certificate material its outbound
// clients present. UseTLS wraps the listener with the fleet's certificate
// pair; clientCAFile additionally makes it mutual.
type GrpcServerConfig struct {
	Enabled  bool   `mapstructure:"enabled"`
	Port     string `mapstructure:"port"`
	UseTLS   bool   `mapstructure:"useTLS"`
	CertFile string `mapstructure:"certFile"`
	KeyFile  string `mapstructure:"keyFile"`
	// ClientCAFile turns the listener into mTLS: when set, every client must
	// present a certificate signed by this CA. Empty keeps one-way TLS.
	ClientCAFile string `mapstructure:"clientCAFile"`
	// CAFile is the bundle outbound clients (capability scrapes, the profile
	// service dial) verify servers against. Empty skips verification, which is
	// how the fleet's self-signed certificates work without a shared root.
	CAFile string `mapstructure:"caFile"`
	// ClientCertFile and ClientKeyFile identify this service to peers that
	// enforce mTLS (their clientCAFile).
	ClientCertFile string `mapstructure:"clientCertFile"`
	ClientKeyFile  string `mapstructure:"clientKeyFile"`
}

type WebSocketConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Path    string `mapstructure:"path"`
	// RealtimeBasePath mounts the HTTP realtime ingress: POST {base}/write,
	// GET/POST {base}/listen (SSE) and GET {base}/listeners.
	RealtimeBasePath     string `mapstructure:"realtimeBasePath"`
	AuthService          string `mapstructure:"authService"`
	AuthUseTLS           bool   `mapstructure:"authUseTLS"`
	AuthTLSSkipVerify    bool   `mapstructure:"authTlsSkipVerify"`
	AuthTLSServerName    string `mapstructure:"authTlsServerName"`
	ProfileService       string `mapstructure:"profileService"`
	ProfileUseTLS        bool   `mapstructure:"profileUseTLS"`
	ProfileTLSServerName string `mapstructure:"profileTlsServerName"`
	KeepAliveSeconds     int    `mapstructure:"keepAliveSeconds"`
	MaxMessageBytes      int64  `mapstructure:"maxMessageBytes"`
	DefaultNamespace     string `mapstructure:"defaultNamespace"`
	// AckTracking enables at-least-once delivery for ack-tracked pushes
	// (messages.*). It needs Redis; without it pushes stay fire-and-forget.
	AckTracking         bool `mapstructure:"ackTracking"`
	AckRetrySeconds     int  `mapstructure:"ackRetrySeconds"`
	AckRetentionSeconds int  `mapstructure:"ackRetentionSeconds"`
	AckMaxPending       int  `mapstructure:"ackMaxPending"`
	AckMaxAttempts      int  `mapstructure:"ackMaxAttempts"`
}

type RouteRule struct {
	Path    string `mapstructure:"path"`    // source path pattern (e.g., "/ws", "/.well-known/openid-configuration")
	Service string `mapstructure:"service"` // target service name
	Target  string `mapstructure:"target"`  // target path on backend (e.g., "/api/ws", "/auth/.well-known/openid-configuration")
	Prefix  bool   `mapstructure:"prefix"`  // if true, match path prefix (e.g., "/activitypub/**")
}

type MaintenanceConfig struct {
	Enabled  bool     `mapstructure:"enabled"`
	Mode     string   `mapstructure:"mode"`
	Services []string `mapstructure:"services"`
}

func Load(configPath string) (*Config, error) {
	viper.Reset()
	viper.SetConfigType("toml")
	viper.SetConfigFile(configPath)

	viper.SetDefault("endpoints.serviceNames", []string{"ring", "pass", "drive", "sphere", "develop", "insight", "zone", "messager"})
	viper.SetDefault("endpoints.coreServiceNames", []string{"ring", "pass", "drive", "sphere"})
	viper.SetDefault("nats.url", "")
	viper.SetDefault("nats.websocketSubjectPrefix", "websocket_")
	viper.SetDefault("health.checkIntervalSeconds", 10)
	viper.SetDefault("server.port", "6000")
	viper.SetDefault("server.readTimeout", 60*time.Second)
	viper.SetDefault("server.writeTimeout", 60*time.Second)
	viper.SetDefault("proxy.trustedProxyHops", 0)
	viper.SetDefault("grpc.enabled", true)
	viper.SetDefault("grpc.port", "7001")
	viper.SetDefault("siteUrl", "http://localhost:3000")

	viper.SetDefault("cache.serializer", "JSON")
	viper.SetDefault("cache.redisUrl", "")
	viper.SetDefault("rateLimit.enabled", false)
	viper.SetDefault("rateLimit.requestsPerMinute", 240)
	viper.SetDefault("rateLimit.burstAllowance", 30)
	viper.SetDefault("rateLimit.mutationRequestsPerMinute", 60)
	viper.SetDefault("rateLimit.mutationBurstAllowance", 15)
	viper.SetDefault("rateLimit.challengeRequestsPerMinute", 4)
	viper.SetDefault("rateLimit.challengeBurstAllowance", 1)
	viper.SetDefault("rateLimit.captchaGraceSeconds", 300)
	viper.SetDefault("rateLimit.captchaJwksUrl", "")
	viper.SetDefault("rateLimit.captchaIssuer", "")
	viper.SetDefault("rateLimit.captchaAudience", "")
	viper.SetDefault("rateLimit.captchaCookieName", "CaptchaToken")
	viper.SetDefault("discovery.enabled", false)
	viper.SetDefault("discovery.prefix", "blade:discovery")
	viper.SetDefault("discovery.leaseSeconds", 30)
	viper.SetDefault("discovery.leaderLeaseSeconds", 15)
	viper.SetDefault("discovery.registrationToken", "")
	viper.SetDefault("discovery.relayServiceName", "relay")
	viper.SetDefault("configHub.prefix", "blade:confighub")

	viper.SetDefault("websocket.enabled", true)
	viper.SetDefault("websocket.path", "/ws")
	viper.SetDefault("websocket.realtimeBasePath", "/realtime")
	viper.SetDefault("websocket.authService", "pass")
	viper.SetDefault("websocket.authUseTLS", false)
	viper.SetDefault("websocket.authTlsSkipVerify", false)
	viper.SetDefault("websocket.authTlsServerName", "")
	viper.SetDefault("websocket.profileService", "pass")
	viper.SetDefault("websocket.profileUseTLS", false)
	viper.SetDefault("websocket.profileTlsServerName", "")
	viper.SetDefault("websocket.keepAliveSeconds", 60)
	viper.SetDefault("websocket.maxMessageBytes", 4096)
	viper.SetDefault("websocket.ackTracking", false)
	viper.SetDefault("websocket.ackRetrySeconds", 3)
	viper.SetDefault("websocket.ackRetentionSeconds", 600)
	viper.SetDefault("websocket.ackMaxPending", 256)
	viper.SetDefault("websocket.ackMaxAttempts", 20)
	viper.SetDefault("maintenance.enabled", false)
	viper.SetDefault("maintenance.mode", "full")
	viper.SetDefault("maintenance.services", []string{})

	viper.SetDefault("routes", []RouteRule{
		{Path: "/.well-known/openid-configuration", Service: "pass", Target: "/auth/.well-known/openid-configuration", Prefix: false},
		{Path: "/.well-known/jwks", Service: "pass", Target: "/auth/.well-known/jwks", Prefix: false},
		{Path: "/.well-known/webfinger", Service: "sphere", Target: "/fediverse/.well-known/webfinger", Prefix: false},
		{Path: "/activitypub", Service: "sphere", Target: "/activitypub", Prefix: true},
		{Path: "/api/activitypub", Service: "sphere", Target: "/activitypub", Prefix: true},
		// Legacy filesystem prefix used by older Solian clients.
		{Path: "/fs", Service: "drive", Target: "/api", Prefix: true},
	})

	if err := viper.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}
	applyLegacyAliases()

	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	aliases, err := normalizeDiscoveryAliases(cfg.Discovery.Aliases)
	if err != nil {
		return nil, fmt.Errorf("invalid discovery aliases: %w", err)
	}
	cfg.Discovery.Aliases = aliases
	cfg.Health.CheckTimeout = 5 * time.Second

	return &cfg, nil
}

// normalizeDiscoveryAliases lowercases the alias table and rejects entries
// that would make resolution ambiguous. An alias target must be a registered
// service name, never another alias, so a single lookup is always enough.
func normalizeDiscoveryAliases(aliases map[string]string) (map[string]string, error) {
	if len(aliases) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(aliases))
	for alias, target := range aliases {
		alias = strings.ToLower(strings.TrimSpace(alias))
		target = strings.ToLower(strings.TrimSpace(target))
		if alias == "" || target == "" {
			return nil, fmt.Errorf("alias and target must not be empty")
		}
		if alias == target {
			return nil, fmt.Errorf("alias %q points at itself", alias)
		}
		if _, exists := out[alias]; exists {
			return nil, fmt.Errorf("duplicate alias %q", alias)
		}
		out[alias] = target
	}
	for alias, target := range out {
		if _, chained := out[target]; chained {
			return nil, fmt.Errorf("alias %q targets %q, which is itself an alias; chains are not supported", alias, target)
		}
	}
	return out, nil
}

func applyLegacyAliases() {
	if !hasNewGRPCConfig() && hasLegacyGRPCConfig() {
		viper.Set("grpc", viper.Get("grpcServer"))
	}
	if !hasNewWebSocketConfig() && hasLegacyWebSocketConfig() {
		viper.Set("websocket", viper.Get("websocketGateway"))
	}
	if !hasNewRoutesConfig() && hasLegacyRoutesConfig() {
		viper.Set("routes", viper.Get("specialRoutes.routes"))
	}
	if !hasNewMaintenanceConfig() && hasLegacyMaintenanceConfig() {
		viper.Set("maintenance", viper.Get("maintaince"))
	}
}

func hasNewGRPCConfig() bool {
	return viper.InConfig("grpc.enabled") || viper.InConfig("grpc.port")
}

func hasLegacyGRPCConfig() bool {
	return viper.InConfig("grpcServer.enabled") || viper.InConfig("grpcServer.port")
}

func hasNewWebSocketConfig() bool {
	return viper.InConfig("websocket.enabled") ||
		viper.InConfig("websocket.path") ||
		viper.InConfig("websocket.realtimeBasePath") ||
		viper.InConfig("websocket.authService") ||
		viper.InConfig("websocket.authUseTLS") ||
		viper.InConfig("websocket.authTlsSkipVerify") ||
		viper.InConfig("websocket.authTlsServerName") ||
		viper.InConfig("websocket.keepAliveSeconds") ||
		viper.InConfig("websocket.maxMessageBytes")
}

func hasLegacyWebSocketConfig() bool {
	return viper.InConfig("websocketGateway.enabled") ||
		viper.InConfig("websocketGateway.path") ||
		viper.InConfig("websocketGateway.realtimeBasePath") ||
		viper.InConfig("websocketGateway.authService") ||
		viper.InConfig("websocketGateway.authUseTLS") ||
		viper.InConfig("websocketGateway.authTlsSkipVerify") ||
		viper.InConfig("websocketGateway.authTlsServerName") ||
		viper.InConfig("websocketGateway.keepAliveSeconds") ||
		viper.InConfig("websocketGateway.maxMessageBytes")
}

func hasNewRoutesConfig() bool {
	return viper.InConfig("routes")
}

func hasLegacyRoutesConfig() bool {
	return viper.InConfig("specialRoutes.routes")
}

func hasNewMaintenanceConfig() bool {
	return viper.InConfig("maintenance.enabled") ||
		viper.InConfig("maintenance.mode") ||
		viper.InConfig("maintenance.services")
}

func hasLegacyMaintenanceConfig() bool {
	return viper.InConfig("maintaince.enabled") ||
		viper.InConfig("maintaince.mode") ||
		viper.InConfig("maintaince.services")
}

func GetServiceHttp(serviceName string) string {
	return viper.GetString(fmt.Sprintf("services.%s.http", serviceName))
}

func GetServiceGrpc(serviceName string) string {
	return viper.GetString(fmt.Sprintf("services.%s.grpc", serviceName))
}
