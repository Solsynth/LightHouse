// Package config loads the Sphere service configuration.
package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/config"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/edgerequester"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/mediaproxy"
)

// PostClassificationConfig configures the optional Persona-backed category
// classifier. It only ever chooses from the categories an administrator has
// already created; an unrecognised post is reported as uncategorized instead
// of growing the taxonomy by itself.
type PostClassificationConfig struct {
	Enabled   bool   `toml:"enabled"`
	AgentID   string `toml:"agentId"`
	AccountID string `toml:"accountId"`
	// DecisionAPI sends a structured state/questions envelope and expects typed
	// answers from an OpenRouter-style Decisions API model. It assigns at most
	// one category per post because a choice question returns a single answer.
	DecisionAPI         bool    `toml:"decisionApi"`
	Interval            string  `toml:"interval"`
	Timeout             string  `toml:"timeout"`
	LookbackDays        int     `toml:"lookbackDays"`
	BatchSize           int     `toml:"batchSize"`
	Concurrency         int     `toml:"concurrency"`
	MaxCategories       int     `toml:"maxCategories"`
	MaxContentChars     int     `toml:"maxContentChars"`
	ConfidenceThreshold float64 `toml:"confidenceThreshold"`
}

// PostSignalConfig configures the optional Persona-backed quality pass. It
// scores spam, toxicity, clickbait and quality so the timeline can derank
// low-quality posts without hiding them. It uses the Decisions API: Persona's
// decision model must be declared with type = "decisions".
type PostSignalConfig struct {
	Enabled         bool   `toml:"enabled"`
	AgentID         string `toml:"agentId"`
	AccountID       string `toml:"accountId"`
	Interval        string `toml:"interval"`
	Timeout         string `toml:"timeout"`
	LookbackDays    int    `toml:"lookbackDays"`
	BatchSize       int    `toml:"batchSize"`
	Concurrency     int    `toml:"concurrency"`
	MaxContentChars int    `toml:"maxContentChars"`
}

// Config is the Sphere configuration: the shared base plus the sections that
// only the content service has.
type Config struct {
	config.Base

	// Posts controls post creation and search defaults.
	Posts struct {
		SearchEngineDefault    string                   `toml:"searchEngineDefault"`
		AutoChainWindowMinutes int                      `toml:"autoChainWindowMinutes"`
		Classification         PostClassificationConfig `toml:"classification"`
		Signals                PostSignalConfig         `toml:"signals"`
	} `toml:"posts"`

	// Analytics controls the append-only event pipeline (views, engagement)
	// and its read-side aggregation.
	Analytics struct {
		BufferSize    int    `toml:"bufferSize"`
		FlushInterval int    `toml:"flushIntervalSeconds"`
		BatchSize     int    `toml:"batchSize"`
		RetentionDays int    `toml:"retentionDays"`
		IPPepper      string `toml:"ipPepper"`
		VisitorCookie string `toml:"visitorCookie"`
	} `toml:"analytics"`

	// ActivityPub is the federation identity of this deployment.
	ActivityPub struct {
		Domain        string `toml:"domain"`
		FileBaseURL   string `toml:"fileBaseUrl"`
		ServerKeyPath string `toml:"serverKeyPath"`
	} `toml:"activitypub"`

	ActivityPubDelivery struct {
		MaxRetries    int `toml:"maxRetries"`
		ConsumerCount int `toml:"consumerCount"`
	} `toml:"activityPubDelivery"`

	// LiveStream configures the LiveKit project used for streams.
	LiveStream struct {
		Endpoint    string `toml:"endpoint"`
		APIKey      string `toml:"apiKey"`
		APISecret   string `toml:"apiSecret"`
		PlaybackURL string `toml:"playbackUrl"`
	} `toml:"liveStream"`

	// Translation selects the outbound translation provider.
	Translation struct {
		Provider  string `toml:"provider"`
		Region    string `toml:"region"`
		ProjectID string `toml:"projectId"`
		SecretID  string `toml:"secretId"`
		SecretKey string `toml:"secretKey"`
	} `toml:"translation"`

	// Automod seeds the automod_rules table on boot.
	Automod struct {
		Rules []AutomodRuleSeed `toml:"rules"`
	} `toml:"automod"`

	// FediverseModeration seeds the fediverse_moderation_rules table on boot.
	FediverseModeration struct {
		Rules []FediverseRuleSeed `toml:"rules"`
	} `toml:"fediverseModeration"`

	// Scrap guards the outbound web reader.
	Scrap struct {
		AllowedSchemes []string `toml:"allowedSchemes"`
	} `toml:"scrap"`

	// MediaProxy rewrites third-party image URLs to signed Blade relay URLs.
	// It is opt-in: disabled or relay-less deployments keep the original
	// external URLs in every response.
	MediaProxy mediaproxy.Config `toml:"mediaProxy"`

	// EdgeWorker relays outbound tasks — OpenGraph link fetches and
	// ActivityPub deliveries — to the shared Cloudflare task worker
	// (shared/platform/edgeworker), so the server's IP never talks to remote
	// hosts directly. Opt-in: an empty target keeps every fetch and delivery
	// local, with the worker path as the only change.
	EdgeWorker edgerequester.Config `toml:"edgeWorker"`
}

// AutomodRuleSeed mirrors the C# Automod:R rules configuration block.
type AutomodRuleSeed struct {
	Name         string `toml:"name"`
	Description  string `toml:"description"`
	Type         string `toml:"type"`
	Action       string `toml:"action"`
	Pattern      string `toml:"pattern"`
	IsRegex      bool   `toml:"isRegex"`
	DerankWeight int    `toml:"derankWeight"`
	IsEnabled    bool   `toml:"isEnabled"`
	Priority     int    `toml:"priority"`
}

// FediverseRuleSeed mirrors the C# FediverseModeration:R rules block.
type FediverseRuleSeed struct {
	Name        string `toml:"name"`
	Description string `toml:"description"`
	Type        string `toml:"type"`
	Action      string `toml:"action"`
	Domain      string `toml:"domain"`
	IsEnabled   bool   `toml:"isEnabled"`
	Priority    int    `toml:"priority"`
}

// Load reads the configuration from path (or $CONFIG_PATH).
func Load(path string) (*Config, error) {
	cfg := &Config{}
	err := config.Load(path, "SPHERE", cfg, applyDefaults, applyEnv, validate)
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

func applyDefaults(cfg *Config) {
	// Ports default to the C# service's ports; Base.ApplyDefaults only fills
	// empty values, so a configured port always wins.
	cfg.HTTP.Port = "5071"
	cfg.GRPC.Port = "7099"
	cfg.Base.ApplyDefaults("sphere")
	if cfg.Posts.SearchEngineDefault == "" {
		cfg.Posts.SearchEngineDefault = "semantic"
	}
	if cfg.Posts.AutoChainWindowMinutes <= 0 {
		cfg.Posts.AutoChainWindowMinutes = 5
	}
	classifier := &cfg.Posts.Classification
	if classifier.Interval == "" {
		classifier.Interval = "10m"
	}
	if classifier.Timeout == "" {
		classifier.Timeout = "30s"
	}
	if classifier.LookbackDays <= 0 {
		classifier.LookbackDays = 45
	}
	if classifier.BatchSize <= 0 {
		classifier.BatchSize = 25
	}
	if classifier.Concurrency <= 0 {
		classifier.Concurrency = 2
	}
	if classifier.MaxCategories <= 0 {
		classifier.MaxCategories = 3
	}
	if classifier.MaxContentChars <= 0 {
		classifier.MaxContentChars = 4000
	}
	// Zero is replaced by the default gate; set -1 to accept every answer.
	if classifier.ConfidenceThreshold == 0 {
		classifier.ConfidenceThreshold = 0.4
	}
	signals := &cfg.Posts.Signals
	if signals.Interval == "" {
		signals.Interval = "15m"
	}
	if signals.Timeout == "" {
		signals.Timeout = "30s"
	}
	if signals.LookbackDays <= 0 {
		signals.LookbackDays = 30
	}
	if signals.BatchSize <= 0 {
		signals.BatchSize = 50
	}
	if signals.Concurrency <= 0 {
		signals.Concurrency = 2
	}
	if signals.MaxContentChars <= 0 {
		signals.MaxContentChars = 4000
	}
	if cfg.ActivityPubDelivery.MaxRetries <= 0 {
		cfg.ActivityPubDelivery.MaxRetries = 5
	}
	if cfg.ActivityPubDelivery.ConsumerCount <= 0 {
		cfg.ActivityPubDelivery.ConsumerCount = 4
	}
	if cfg.Analytics.BufferSize <= 0 {
		cfg.Analytics.BufferSize = 8192
	}
	if cfg.Analytics.FlushInterval <= 0 {
		cfg.Analytics.FlushInterval = 10
	}
	if cfg.Analytics.BatchSize <= 0 {
		cfg.Analytics.BatchSize = 500
	}
	// A negative retention keeps events forever; zero is the 180-day default.
	if cfg.Analytics.RetentionDays < 0 {
		cfg.Analytics.RetentionDays = -1
	}
	if cfg.Analytics.RetentionDays == 0 {
		cfg.Analytics.RetentionDays = 180
	}
	if cfg.Analytics.VisitorCookie == "" {
		cfg.Analytics.VisitorCookie = "sol_visitor"
	}
	if cfg.MediaProxy.RefreshInterval == "" {
		cfg.MediaProxy.RefreshInterval = "30s"
	}
	if cfg.MediaProxy.RequestTimeout == "" {
		cfg.MediaProxy.RequestTimeout = "5s"
	}
	if cfg.EdgeWorker.Timeout == "" {
		cfg.EdgeWorker.Timeout = "10s"
	}
}

func applyEnv(cfg *Config) {
	config.SetStr("SPHERE_SITE_URL", &cfg.SiteUrl)
	config.SetStr("SPHERE_BASE_URL", &cfg.BaseUrl)
	config.SetStr("SPHERE_HTTP_PORT", &cfg.HTTP.Port)
	config.SetStr("SPHERE_GRPC_PORT", &cfg.GRPC.Port)
	config.SetBool("SPHERE_GRPC_USETLS", &cfg.GRPC.UseTLS)
	config.SetStr("SPHERE_GRPC_CERTFILE", &cfg.GRPC.CertFile)
	config.SetStr("SPHERE_GRPC_KEYFILE", &cfg.GRPC.KeyFile)
	config.SetStr("SPHERE_DATABASE__DSN", &cfg.Database.DSN)
	config.SetStr("SPHERE_REDIS_ADDR", &cfg.Redis.Addr)
	config.SetStr("SPHERE_REDIS_PASSWORD", &cfg.Redis.Password)
	config.SetStr("SPHERE_NATS_TARGET", &cfg.NATS.Target)
	config.SetStr("SPHERE_SERVICES_STARGATE__GRPC", &cfg.Services.Stargate.GRPC)
	config.SetStr("SPHERE_SERVICES_PERSONA__GRPC", &cfg.Services.Persona.GRPC)
	config.SetStr("SPHERE_SERVICES_RING__GRPC", &cfg.Services.Ring.GRPC)
	config.SetStr("SPHERE_SERVICES_DRIVE__GRPC", &cfg.Services.Drive.GRPC)
	config.SetStr("SPHERE_SERVICES_WALLET__GRPC", &cfg.Services.Wallet.GRPC)
	config.SetStr("SPHERE_SERVICES_DEVELOP__GRPC", &cfg.Services.Develop.GRPC)
	config.SetStr("SPHERE_SERVICES_BLADE__GRPC", &cfg.Services.Blade.GRPC)
	config.SetStr("SPHERE_ACTIVITYPUB_DOMAIN", &cfg.ActivityPub.Domain)
	config.SetStr("SPHERE_ACTIVITYPUB_FILEBASEURL", &cfg.ActivityPub.FileBaseURL)
	config.SetStr("SPHERE_ACTIVITYPUB_SERVERKEYPATH", &cfg.ActivityPub.ServerKeyPath)
	config.SetStr("SPHERE_LIVESTREAM_ENDPOINT", &cfg.LiveStream.Endpoint)
	config.SetStr("SPHERE_LIVESTREAM_APIKEY", &cfg.LiveStream.APIKey)
	config.SetStr("SPHERE_LIVESTREAM_APISECRET", &cfg.LiveStream.APISecret)
	config.SetStr("SPHERE_LIVESTREAM_PLAYBACKURL", &cfg.LiveStream.PlaybackURL)
	config.SetStr("SPHERE_TRANSLATION_PROVIDER", &cfg.Translation.Provider)
	config.SetInt("SPHERE_SECURITY_TRUSTEDPROXYHOPS", &cfg.Security.TrustedProxyHops)
	config.SetInt("SPHERE_SECURITY_MAXTAKE", &cfg.Security.MaxTake)
	config.SetBool("SPHERE_DISCOVERY_ENABLED", &cfg.Discovery.Enabled)
	config.SetStr("SPHERE_DISCOVERY_TARGET", &cfg.Discovery.Target)
	config.SetStr("SPHERE_DISCOVERY_SERVICE", &cfg.Discovery.Service)
	config.SetStr("SPHERE_DISCOVERY_INSTANCE_ID", &cfg.Discovery.InstanceID)
	config.SetStr("SPHERE_DISCOVERY_HTTP_ENDPOINT", &cfg.Discovery.HttpEndpoint)
	config.SetStr("SPHERE_DISCOVERY_GRPC_ENDPOINT", &cfg.Discovery.GrpcEndpoint)
	config.SetList("SPHERE_MODULES_ENABLED", &cfg.Modules.Enabled)
	config.SetList("SPHERE_MODULES_DISABLED", &cfg.Modules.Disabled)
	config.SetInt("SPHERE_ANALYTICS_BUFFERSIZE", &cfg.Analytics.BufferSize)
	config.SetInt("SPHERE_ANALYTICS_FLUSHINTERVAL", &cfg.Analytics.FlushInterval)
	config.SetInt("SPHERE_ANALYTICS_BATCHSIZE", &cfg.Analytics.BatchSize)
	config.SetInt("SPHERE_ANALYTICS_RETENTIONDAYS", &cfg.Analytics.RetentionDays)
	config.SetStr("SPHERE_ANALYTICS_IP_PEPPER", &cfg.Analytics.IPPepper)
	config.SetStr("SPHERE_ANALYTICS_VISITORCOOKIE", &cfg.Analytics.VisitorCookie)
	config.SetBool("SPHERE_MEDIAPROXY_ENABLED", &cfg.MediaProxy.Enabled)
	config.SetStr("SPHERE_MEDIAPROXY_CATALOGURL", &cfg.MediaProxy.CatalogURL)
	config.SetStr("SPHERE_MEDIAPROXY_SIGNINGKEY", &cfg.MediaProxy.SigningKey)
	config.SetStr("SPHERE_MEDIAPROXY_REFRESHINTERVAL", &cfg.MediaProxy.RefreshInterval)
	config.SetStr("SPHERE_MEDIAPROXY_REQUESTTIMEOUT", &cfg.MediaProxy.RequestTimeout)
	config.SetBool("SPHERE_MEDIAPROXY_TLSSKIPVERIFY", &cfg.MediaProxy.TLSSkipVerify)
	config.SetStr("SPHERE_EDGE_WORKER_TARGET", &cfg.EdgeWorker.Target)
	config.SetStr("SPHERE_EDGE_WORKER_SECRET", &cfg.EdgeWorker.Secret)
	config.SetStr("SPHERE_EDGE_WORKER_TIMEOUT", &cfg.EdgeWorker.Timeout)
	config.SetBool("SPHERE_POSTS_CLASSIFICATION_ENABLED", &cfg.Posts.Classification.Enabled)
	config.SetStr("SPHERE_POSTS_CLASSIFICATION_AGENTID", &cfg.Posts.Classification.AgentID)
	config.SetStr("SPHERE_POSTS_CLASSIFICATION_ACCOUNTID", &cfg.Posts.Classification.AccountID)
	config.SetBool("SPHERE_POSTS_CLASSIFICATION_DECISIONAPI", &cfg.Posts.Classification.DecisionAPI)
	config.SetStr("SPHERE_POSTS_CLASSIFICATION_INTERVAL", &cfg.Posts.Classification.Interval)
	config.SetStr("SPHERE_POSTS_CLASSIFICATION_TIMEOUT", &cfg.Posts.Classification.Timeout)
	config.SetInt("SPHERE_POSTS_CLASSIFICATION_LOOKBACKDAYS", &cfg.Posts.Classification.LookbackDays)
	config.SetInt("SPHERE_POSTS_CLASSIFICATION_BATCHSIZE", &cfg.Posts.Classification.BatchSize)
	config.SetInt("SPHERE_POSTS_CLASSIFICATION_CONCURRENCY", &cfg.Posts.Classification.Concurrency)
	config.SetInt("SPHERE_POSTS_CLASSIFICATION_MAXCATEGORIES", &cfg.Posts.Classification.MaxCategories)
	config.SetInt("SPHERE_POSTS_CLASSIFICATION_MAXCONTENTCHARS", &cfg.Posts.Classification.MaxContentChars)
	config.SetBool("SPHERE_POSTS_SIGNALS_ENABLED", &cfg.Posts.Signals.Enabled)
	config.SetStr("SPHERE_POSTS_SIGNALS_AGENTID", &cfg.Posts.Signals.AgentID)
	config.SetStr("SPHERE_POSTS_SIGNALS_ACCOUNTID", &cfg.Posts.Signals.AccountID)
	config.SetStr("SPHERE_POSTS_SIGNALS_INTERVAL", &cfg.Posts.Signals.Interval)
	config.SetStr("SPHERE_POSTS_SIGNALS_TIMEOUT", &cfg.Posts.Signals.Timeout)
	config.SetInt("SPHERE_POSTS_SIGNALS_LOOKBACKDAYS", &cfg.Posts.Signals.LookbackDays)
	config.SetInt("SPHERE_POSTS_SIGNALS_BATCHSIZE", &cfg.Posts.Signals.BatchSize)
	config.SetInt("SPHERE_POSTS_SIGNALS_CONCURRENCY", &cfg.Posts.Signals.Concurrency)
	config.SetInt("SPHERE_POSTS_SIGNALS_MAXCONTENTCHARS", &cfg.Posts.Signals.MaxContentChars)
}

func validate(cfg *Config) error {
	if strings.TrimSpace(cfg.Database.DSN) == "" {
		return errMissing("database.dsn")
	}
	if err := cfg.MediaProxy.Validate(); err != nil {
		return err
	}
	if cfg.EdgeWorker.Target != "" {
		if err := cfg.EdgeWorker.Validate(); err != nil {
			return err
		}
	}
	if err := validatePostClassification(&cfg.Posts.Classification); err != nil {
		return err
	}
	if err := validatePostSignals(&cfg.Posts.Signals); err != nil {
		return err
	}
	return nil
}

func validatePostSignals(cfg *PostSignalConfig) error {
	if cfg.Enabled {
		if strings.TrimSpace(cfg.AgentID) == "" {
			return errMissing("posts.signals.agentId")
		}
		// accountId is optional: when empty, Persona skips billing for the call.
		if strings.TrimSpace(cfg.AccountID) != "" {
			if _, err := uuid.Parse(strings.TrimSpace(cfg.AccountID)); err != nil {
				return fmt.Errorf("posts.signals.accountId must be a UUID")
			}
		}
	}
	interval, err := time.ParseDuration(cfg.Interval)
	if err != nil || interval <= 0 {
		return fmt.Errorf("posts.signals.interval must be a positive duration")
	}
	timeout, err := time.ParseDuration(cfg.Timeout)
	if err != nil || timeout <= 0 {
		return fmt.Errorf("posts.signals.timeout must be a positive duration")
	}
	if cfg.LookbackDays <= 0 {
		return fmt.Errorf("posts.signals.lookbackDays must be positive")
	}
	if cfg.BatchSize < 1 || cfg.BatchSize > 200 {
		return fmt.Errorf("posts.signals.batchSize must be between 1 and 200")
	}
	if cfg.Concurrency < 1 || cfg.Concurrency > 8 {
		return fmt.Errorf("posts.signals.concurrency must be between 1 and 8")
	}
	if cfg.MaxContentChars < 256 {
		return fmt.Errorf("posts.signals.maxContentChars must be at least 256")
	}
	return nil
}

func validatePostClassification(cfg *PostClassificationConfig) error {
	if cfg.Enabled {
		if strings.TrimSpace(cfg.AgentID) == "" {
			return errMissing("posts.classification.agentId")
		}
		// accountId is optional: when empty, Persona skips billing for the call.
		if strings.TrimSpace(cfg.AccountID) != "" {
			if _, err := uuid.Parse(strings.TrimSpace(cfg.AccountID)); err != nil {
				return fmt.Errorf("posts.classification.accountId must be a UUID")
			}
		}
	}
	interval, err := time.ParseDuration(cfg.Interval)
	if err != nil || interval <= 0 {
		return fmt.Errorf("posts.classification.interval must be a positive duration")
	}
	timeout, err := time.ParseDuration(cfg.Timeout)
	if err != nil || timeout <= 0 {
		return fmt.Errorf("posts.classification.timeout must be a positive duration")
	}
	if cfg.LookbackDays <= 0 {
		return fmt.Errorf("posts.classification.lookbackDays must be positive")
	}
	if cfg.BatchSize < 1 || cfg.BatchSize > 200 {
		return fmt.Errorf("posts.classification.batchSize must be between 1 and 200")
	}
	if cfg.Concurrency < 1 || cfg.Concurrency > 8 {
		return fmt.Errorf("posts.classification.concurrency must be between 1 and 8")
	}
	if cfg.MaxCategories < 1 || cfg.MaxCategories > 8 {
		return fmt.Errorf("posts.classification.maxCategories must be between 1 and 8")
	}
	if cfg.MaxContentChars < 256 {
		return fmt.Errorf("posts.classification.maxContentChars must be at least 256")
	}
	if cfg.ConfidenceThreshold < -1 || cfg.ConfidenceThreshold > 1 {
		return fmt.Errorf("posts.classification.confidenceThreshold must be between -1 and 1")
	}
	return nil
}

type errMissing string

func (e errMissing) Error() string { return "missing required setting: " + string(e) }
