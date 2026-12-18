package config

import (
	"strings"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/config"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/mediaproxy"
)

// Config holds the Pulsar service configuration.
type Config struct {
	config.Base

	// Metadata configures the upstream services the metadata engine queries.
	// Empty endpoint values select the provider's public upstream; the values
	// exist so a deployment can point at a mirror or a local test server.
	Metadata struct {
		// UserAgent is sent to every upstream provider. The default names
		// Pulsar and carries the fleet's contact URL, which MusicBrainz's
		// terms and Bangumi's client guidance require.
		UserAgent              string `toml:"userAgent"`
		MusicBrainzBaseURL     string `toml:"musicBrainzBaseUrl"`
		MusicBrainzCoverArtURL string `toml:"musicBrainzCoverArtUrl"`
		AniListEndpoint        string `toml:"anilistEndpoint"`
		SteamBaseURL           string `toml:"steamBaseUrl"`
		// BangumiBaseURL points at the bgm.tv API. Its access token is
		// optional: the public endpoints work without one, but a token raises
		// the account's quota and lets NSFW subjects be fetched.
		BangumiBaseURL     string `toml:"bangumiBaseUrl"`
		BangumiAccessToken string `toml:"bangumiAccessToken"`
		// NeoDBBaseURL points at the open NeoDB catalog. It answers the
		// literature domain, which is separate from Bangumi's manga and
		// light-novel books. The public API needs no key.
		NeoDBBaseURL string `toml:"neodbBaseUrl"`
		// TMDbAPIKey enables movie and TV search. Empty leaves the video
		// domain with only locally cached catalog rows.
		TMDbAPIKey  string `toml:"tmdbApiKey"`
		TMDbBaseURL string `toml:"tmdbBaseUrl"`
	} `toml:"metadata"`

	// Bangumi configures the collection mirror. Account linking itself lives
	// in Stargate, which owns the OAuth app and refreshes the token; Pulsar
	// only reads the API with the token Stargate hands it.
	Bangumi struct {
		// APIBaseURL is the api.bgm.tv base. Empty falls back to the metadata
		// Bangumi base and then to the public API.
		APIBaseURL string `toml:"apiBaseUrl"`
		// UserAgent identifies Pulsar to Bangumi. Empty falls back to the
		// metadata UserAgent.
		UserAgent string `toml:"userAgent"`
		// SyncIntervalMinutes is how often linked accounts are reconciled.
		// Zero selects the 30-minute default; a negative value disables the
		// background job (manual sync still works).
		SyncIntervalMinutes int `toml:"syncIntervalMinutes"`
		// ConflictPolicy decides what happens when both sides changed since
		// the last reconciliation: "local", "remote" (default) or "newest".
		ConflictPolicy string `toml:"conflictPolicy"`
	} `toml:"bangumi"`

	// Lyrics configures the upstreams Pulsar queries on the app's behalf.
	// GroovyBox no longer calls these services itself: the LRCLIB lookup and
	// the model-backed translation both travel through this service, so one
	// shared cache, one rate limit and one place to swap an upstream.
	Lyrics struct {
		// UserAgent is sent to LRCLIB. Empty reuses the metadata user agent,
		// which carries the deployment's contact URL.
		UserAgent string `toml:"userAgent"`
		// LRCLIBBaseURL is the public LRCLIB API. Empty selects the public
		// service; set it to a mirror or a test server when needed.
		LRCLIBBaseURL string `toml:"lrclibBaseUrl"`
		// TranslationAgent names the Persona agent that answers lyric
		// translations over DyPersonalityService/Complete. Empty disables
		// model-backed translation through Pulsar.
		TranslationAgent string `toml:"translationAgent"`
		// TranslationModel optionally overrides the model the translation
		// agent runs with. Empty keeps the agent's configured model.
		TranslationModel string `toml:"translationModel"`
	} `toml:"lyrics"`

	// Rewind configures the yearly Rewind aggregation.
	Rewind struct {
		// SummaryAgent names the Persona agent that writes each section's
		// summary and the overall rewind summary over
		// DyPersonalityService/Complete. Empty disables summaries; entries
		// still generate with their raw service payloads.
		SummaryAgent string `toml:"summaryAgent"`
		// SummaryModel optionally overrides the model the summary agent runs
		// with. Empty keeps the agent's configured model.
		SummaryModel string `toml:"summaryModel"`
	} `toml:"rewind"`

	// LibrarySync configures the per-account library mirror GroovyBox syncs.
	LibrarySync struct {
		// RetentionDays is how long a tombstone stays visible to pulls before
		// the purge job removes it.
		RetentionDays int `toml:"retentionDays"`
		// MaxBatch caps one push request and one pull page.
		MaxBatch int `toml:"maxBatch"`
		// DevAccountHeader names a request header whose UUID value is trusted
		// as the account id. It bypasses fleet auth entirely and is a local
		// development switch: it must stay empty in any deployed config.
		DevAccountHeader string `toml:"devAccountHeader"`
	} `toml:"librarySync"`

	// Scrobbler gates when a played session or a synced library play becomes a
	// scrobble in the history.
	Scrobbler Scrobbler `toml:"scrobbler"`

	// AppleMusic configures server-side ES256 Developer Token minting for
	// non-Apple GroovyBox clients (Android, Web, Windows, Linux) so client apps
	// never bundle the .p8 private key.
	AppleMusic struct {
		// TeamID is the 10-character Apple Developer Team ID (`iss` claim).
		TeamID string `toml:"teamId"`
		// KeyID is the 10-character MusicKit Key ID (`kid` header).
		KeyID string `toml:"keyId"`
		// PrivateKeyPath points to the downloaded AuthKey_<KEYID>.p8 file.
		PrivateKeyPath string `toml:"privateKeyPath"`
		// PrivateKeyPEM holds the inline PEM contents of the .p8 key when
		// injected via environment variables or container secrets.
		PrivateKeyPEM string `toml:"privateKeyPem"`
		// TokenTTLHours is the lifetime of each minted developer JWT in hours.
		// Zero defaults to 12 hours; Apple caps developer tokens at 180 days (4320h).
		TokenTTLHours int `toml:"tokenTtlHours"`
	} `toml:"appleMusic"`

	// MediaProxy rewrites third-party artwork URLs to signed Blade relay URLs.
	// It is opt-in: disabled or relay-less deployments keep the original
	// external URLs in every response.
	MediaProxy mediaproxy.Config `toml:"mediaProxy"`
}

// Scrobbler carries the auto-scrobble thresholds shared by the sessions and
// library sync modules.
type Scrobbler struct {
	AutoScrobbleThresholdPercent int `toml:"autoScrobbleThresholdPercent"`
	AutoScrobbleMinSeconds       int `toml:"autoScrobbleMinSeconds"`
	MaxBatchScrobble             int `toml:"maxBatchScrobble"`
}

// Load loads configuration from path or environment.
func Load(path string) (*Config, error) {
	cfg := &Config{}
	err := config.Load(path, "PULSAR", cfg, applyDefaults, applyEnv, validate)
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

func applyDefaults(cfg *Config) {
	cfg.HTTP.Port = "5073"
	cfg.GRPC.Port = "7101"
	cfg.Base.ApplyDefaults("pulsar")

	if cfg.LibrarySync.RetentionDays <= 0 {
		cfg.LibrarySync.RetentionDays = 90
	}
	if cfg.LibrarySync.MaxBatch <= 0 {
		cfg.LibrarySync.MaxBatch = 500
	}
	if cfg.Scrobbler.AutoScrobbleThresholdPercent <= 0 {
		cfg.Scrobbler.AutoScrobbleThresholdPercent = 50
	}
	if cfg.Scrobbler.AutoScrobbleMinSeconds <= 0 {
		cfg.Scrobbler.AutoScrobbleMinSeconds = 240
	}
	if cfg.Scrobbler.MaxBatchScrobble <= 0 {
		cfg.Scrobbler.MaxBatchScrobble = 50
	}
	if cfg.MediaProxy.RefreshInterval == "" {
		cfg.MediaProxy.RefreshInterval = "30s"
	}
	if cfg.MediaProxy.RequestTimeout == "" {
		cfg.MediaProxy.RequestTimeout = "5s"
	}
}

// normalizeLyrics fills the upstream defaults from the deployment's metadata
// settings. Explicit values are never replaced.
func normalizeLyrics(cfg *Config) {
	if strings.TrimSpace(cfg.Lyrics.LRCLIBBaseURL) == "" {
		cfg.Lyrics.LRCLIBBaseURL = "https://lrclib.net"
	}
	if strings.TrimSpace(cfg.Lyrics.UserAgent) == "" {
		cfg.Lyrics.UserAgent = cfg.Metadata.UserAgent
	}
	if strings.TrimSpace(cfg.Lyrics.UserAgent) == "" {
		cfg.Lyrics.UserAgent = "Pulsar/1.0 (+https://solsynth.dev)"
	}
	cfg.Lyrics.LRCLIBBaseURL = strings.TrimRight(strings.TrimSpace(cfg.Lyrics.LRCLIBBaseURL), "/")
	cfg.Lyrics.TranslationAgent = strings.TrimSpace(cfg.Lyrics.TranslationAgent)
	cfg.Lyrics.TranslationModel = strings.TrimSpace(cfg.Lyrics.TranslationModel)
	cfg.Rewind.SummaryAgent = strings.TrimSpace(cfg.Rewind.SummaryAgent)
	cfg.Rewind.SummaryModel = strings.TrimSpace(cfg.Rewind.SummaryModel)
}

// normalizeBangumi fills the OAuth and API defaults from the deployment's
// public URLs. It runs after TOML and environment overrides so an explicit
// value is never replaced.
func normalizeBangumi(cfg *Config) {
	b := &cfg.Bangumi
	if strings.TrimSpace(b.APIBaseURL) == "" {
		b.APIBaseURL = strings.TrimSpace(cfg.Metadata.BangumiBaseURL)
	}
	if strings.TrimSpace(b.APIBaseURL) == "" {
		b.APIBaseURL = "https://api.bgm.tv"
	}
	if strings.TrimSpace(b.UserAgent) == "" {
		b.UserAgent = cfg.Metadata.UserAgent
	}
	if b.SyncIntervalMinutes == 0 {
		b.SyncIntervalMinutes = 30
	}
	switch strings.ToLower(strings.TrimSpace(b.ConflictPolicy)) {
	case "local", "remote", "newest":
		b.ConflictPolicy = strings.ToLower(strings.TrimSpace(b.ConflictPolicy))
	default:
		b.ConflictPolicy = "remote"
	}
}

func applyEnv(cfg *Config) {
	config.SetStr("PULSAR_SITE_URL", &cfg.SiteUrl)
	config.SetStr("PULSAR_BASE_URL", &cfg.BaseUrl)
	config.SetStr("PULSAR_HTTP_PORT", &cfg.HTTP.Port)
	config.SetStr("PULSAR_GRPC_PORT", &cfg.GRPC.Port)
	config.SetBool("PULSAR_GRPC_USETLS", &cfg.GRPC.UseTLS)
	config.SetStr("PULSAR_GRPC_CERTFILE", &cfg.GRPC.CertFile)
	config.SetStr("PULSAR_GRPC_KEYFILE", &cfg.GRPC.KeyFile)
	config.SetStr("PULSAR_DATABASE__DSN", &cfg.Database.DSN)
	config.SetStr("PULSAR_REDIS_ADDR", &cfg.Redis.Addr)
	config.SetStr("PULSAR_REDIS_PASSWORD", &cfg.Redis.Password)
	config.SetStr("PULSAR_NATS_TARGET", &cfg.NATS.Target)
	config.SetStr("PULSAR_METADATA_USERAGENT", &cfg.Metadata.UserAgent)
	config.SetStr("PULSAR_METADATA_MUSICBRAINZBASEURL", &cfg.Metadata.MusicBrainzBaseURL)
	config.SetStr("PULSAR_METADATA_MUSICBRAINZCOVERARTURL", &cfg.Metadata.MusicBrainzCoverArtURL)
	config.SetStr("PULSAR_METADATA_ANILISTENDPOINT", &cfg.Metadata.AniListEndpoint)
	config.SetStr("PULSAR_METADATA_STEAMBASEURL", &cfg.Metadata.SteamBaseURL)
	config.SetStr("PULSAR_METADATA_BANGUMIBASEURL", &cfg.Metadata.BangumiBaseURL)
	config.SetStr("PULSAR_METADATA_BANGUMIACCESSTOKEN", &cfg.Metadata.BangumiAccessToken)
	config.SetStr("PULSAR_METADATA_TMDBAPIKEY", &cfg.Metadata.TMDbAPIKey)
	config.SetStr("PULSAR_METADATA_TMDBBASEURL", &cfg.Metadata.TMDbBaseURL)
	config.SetStr("PULSAR_LYRICS_USERAGENT", &cfg.Lyrics.UserAgent)
	config.SetStr("PULSAR_LYRICS_LRCLIBBASEURL", &cfg.Lyrics.LRCLIBBaseURL)
	config.SetStr("PULSAR_LYRICS_TRANSLATIONAGENT", &cfg.Lyrics.TranslationAgent)
	config.SetStr("PULSAR_LYRICS_TRANSLATIONMODEL", &cfg.Lyrics.TranslationModel)
	config.SetStr("PULSAR_REWIND_SUMMARYAGENT", &cfg.Rewind.SummaryAgent)
	config.SetStr("PULSAR_REWIND_SUMMARYMODEL", &cfg.Rewind.SummaryModel)
	config.SetStr("PULSAR_SERVICES_STARGATE__GRPC", &cfg.Services.Stargate.GRPC)
	config.SetStr("PULSAR_SERVICES_PULSAR__GRPC", &cfg.Services.Pulsar.GRPC)
	config.SetStr("PULSAR_SERVICES_PERSONA__GRPC", &cfg.Services.Persona.GRPC)
	config.SetStr("PULSAR_SERVICES_SPHERE__GRPC", &cfg.Services.Sphere.GRPC)
	config.SetStr("PULSAR_SERVICES_MESSAGER__GRPC", &cfg.Services.Messager.GRPC)
	config.SetStr("PULSAR_SERVICES_METOER__GRPC", &cfg.Services.Metoer.GRPC)
	config.SetStr("PULSAR_SERVICES_RING__GRPC", &cfg.Services.Ring.GRPC)
	config.SetStr("PULSAR_SERVICES_VALVE__GRPC", &cfg.Services.Valve.GRPC)
	config.SetStr("PULSAR_SERVICES_IDEASK__GRPC", &cfg.Services.Ideask.GRPC)
	config.SetStr("PULSAR_SERVICES_FLYWHEEL__GRPC", &cfg.Services.Flywheel.GRPC)
	config.SetStr("PULSAR_SERVICES_EXPRESS__GRPC", &cfg.Services.Express.GRPC)
	config.SetStr("PULSAR_SERVICES_ELECPOSTAL__GRPC", &cfg.Services.Elecpostal.GRPC)
	config.SetStr("PULSAR_SERVICES_DRIVE__GRPC", &cfg.Services.Drive.GRPC)
	config.SetStr("PULSAR_SERVICES_WALLET__GRPC", &cfg.Services.Wallet.GRPC)
	config.SetStr("PULSAR_SERVICES_DEVELOP__GRPC", &cfg.Services.Develop.GRPC)
	config.SetStr("PULSAR_SERVICES_BLADE__GRPC", &cfg.Services.Blade.GRPC)
	config.SetInt("PULSAR_LIBRARYSYNC_RETENTIONDAYS", &cfg.LibrarySync.RetentionDays)
	config.SetInt("PULSAR_LIBRARYSYNC_MAXBATCH", &cfg.LibrarySync.MaxBatch)
	config.SetStr("PULSAR_LIBRARYSYNC_DEVACCOUNTHEADER", &cfg.LibrarySync.DevAccountHeader)
	config.SetStr("PULSAR_BANGUMI_APIBASEURL", &cfg.Bangumi.APIBaseURL)
	config.SetStr("PULSAR_BANGUMI_USERAGENT", &cfg.Bangumi.UserAgent)
	config.SetInt("PULSAR_BANGUMI_SYNCINTERVALMINUTES", &cfg.Bangumi.SyncIntervalMinutes)
	config.SetStr("PULSAR_BANGUMI_CONFLICTPOLICY", &cfg.Bangumi.ConflictPolicy)
	config.SetInt("PULSAR_SECURITY_TRUSTEDPROXYHOPS", &cfg.Security.TrustedProxyHops)
	config.SetInt("PULSAR_SECURITY_MAXTAKE", &cfg.Security.MaxTake)
	config.SetBool("PULSAR_DISCOVERY_ENABLED", &cfg.Discovery.Enabled)
	config.SetStr("PULSAR_DISCOVERY_TARGET", &cfg.Discovery.Target)
	config.SetStr("PULSAR_DISCOVERY_SERVICE", &cfg.Discovery.Service)
	config.SetStr("PULSAR_DISCOVERY_INSTANCE_ID", &cfg.Discovery.InstanceID)
	config.SetStr("PULSAR_DISCOVERY_HTTP_ENDPOINT", &cfg.Discovery.HttpEndpoint)
	config.SetStr("PULSAR_DISCOVERY_GRPC_ENDPOINT", &cfg.Discovery.GrpcEndpoint)
	config.SetList("PULSAR_MODULES_ENABLED", &cfg.Modules.Enabled)
	config.SetList("PULSAR_MODULES_DISABLED", &cfg.Modules.Disabled)
	config.SetBool("PULSAR_MEDIAPROXY_ENABLED", &cfg.MediaProxy.Enabled)
	config.SetStr("PULSAR_MEDIAPROXY_CATALOGURL", &cfg.MediaProxy.CatalogURL)
	config.SetStr("PULSAR_MEDIAPROXY_SIGNINGKEY", &cfg.MediaProxy.SigningKey)
	config.SetStr("PULSAR_MEDIAPROXY_REFRESHINTERVAL", &cfg.MediaProxy.RefreshInterval)
	config.SetStr("PULSAR_MEDIAPROXY_REQUESTTIMEOUT", &cfg.MediaProxy.RequestTimeout)
	config.SetBool("PULSAR_MEDIAPROXY_TLSSKIPVERIFY", &cfg.MediaProxy.TLSSkipVerify)
	config.SetStr("PULSAR_APPLEMUSIC_TEAMID", &cfg.AppleMusic.TeamID)
	config.SetStr("PULSAR_APPLEMUSIC_KEYID", &cfg.AppleMusic.KeyID)
	config.SetStr("PULSAR_APPLEMUSIC_PRIVATEKEYPATH", &cfg.AppleMusic.PrivateKeyPath)
	config.SetStr("PULSAR_APPLEMUSIC_PRIVATEKEYPEM", &cfg.AppleMusic.PrivateKeyPEM)
	config.SetInt("PULSAR_APPLEMUSIC_TOKENTTLHOURS", &cfg.AppleMusic.TokenTTLHours)
	normalizeLyrics(cfg)
	normalizeBangumi(cfg)
	normalizeAppleMusic(cfg)
}

func normalizeAppleMusic(cfg *Config) {
	cfg.AppleMusic.TeamID = strings.TrimSpace(cfg.AppleMusic.TeamID)
	cfg.AppleMusic.KeyID = strings.TrimSpace(cfg.AppleMusic.KeyID)
	cfg.AppleMusic.PrivateKeyPath = strings.TrimSpace(cfg.AppleMusic.PrivateKeyPath)
	cfg.AppleMusic.PrivateKeyPEM = strings.TrimSpace(cfg.AppleMusic.PrivateKeyPEM)
	if cfg.AppleMusic.TokenTTLHours <= 0 {
		cfg.AppleMusic.TokenTTLHours = 12
	}
	// Apple MusicKit rejects developer tokens valid for longer than 6 months (180 days).
	if cfg.AppleMusic.TokenTTLHours > 4320 {
		cfg.AppleMusic.TokenTTLHours = 4320
	}
}

func validate(cfg *Config) error {
	if strings.TrimSpace(cfg.Database.DSN) == "" {
		return errMissing("database.dsn")
	}
	if err := cfg.MediaProxy.Validate(); err != nil {
		return err
	}
	return nil
}

type errMissing string

func (e errMissing) Error() string { return "missing required setting: " + string(e) }
