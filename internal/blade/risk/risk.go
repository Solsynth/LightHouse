// Package risk implements Blade's edge risk control: a per-client token bucket
// that challenges heavy or bot-like traffic with HTTP 423 and accepts a
// unified captcha proof token to grant a short grace window.
package risk

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"srv.solsynth.dev/sosys/blade/config"
	"srv.solsynth.dev/sosys/blade/proxy"
)

const (
	// HeaderCaptchaToken is the request header carrying a unified captcha proof
	// token. Browsers may instead carry it in the CaptchaToken cookie.
	HeaderCaptchaToken = "X-Captcha-Token"
	// HeaderCaptchaRequired is set on every 423 challenge so clients can tell
	// risk-control challenges apart from other Locked errors.
	HeaderCaptchaRequired = "X-Captcha-Required"
	// HeaderCaptchaHeader tells the client which header name to populate.
	HeaderCaptchaHeader = "X-Captcha-Header"

	// CodeCaptchaRequired is the ApiError code for a risk-control challenge.
	CodeCaptchaRequired = "CAPTCHA_REQUIRED"

	// DefaultCaptchaCookieName is the cookie a browser client sets to deliver
	// the captcha proof to the gateway without a custom header.
	DefaultCaptchaCookieName = "CaptchaToken"
)

var (
	// ErrDisabled is returned when rateLimit.enabled is false.
	ErrDisabled = errors.New("risk control is disabled")
	// ErrJWKSMissing is returned when risk control is enabled without a JWKS
	// endpoint to verify unified captcha proof tokens.
	ErrJWKSMissing = errors.New("rateLimit.captchaJwksUrl is empty and no stargate service endpoint is configured")
)

// Store is the small state layer risk control needs. Redis implements it for
// multi-replica deployments; the memory implementation is for development and
// tests.
type Store interface {
	Take(ctx context.Context, key string, capacity, refillPerMs float64, ttl time.Duration, now time.Time) (bool, error)
	InGrace(ctx context.Context, key string, now time.Time) (bool, error)
	GrantGrace(ctx context.Context, key string, ttl time.Duration, now time.Time) error
	ResetBucket(ctx context.Context, key string) error
	// MarkCaptchaUsed returns true when this jti was newly consumed.
	MarkCaptchaUsed(ctx context.Context, jti string, ttl time.Duration, now time.Time) (bool, error)
}

// CaptchaClaims is the subset of the unified captcha JWT risk control needs.
type CaptchaClaims struct {
	ID        string
	Provider  string
	Kind      string
	Action    string
	IP        string
	Subject   string
	ExpiresAt time.Time
}

// Option customizes a Controller for tests.
type Option func(*Controller)

// WithClock overrides the controller clock.
func WithClock(now func() time.Time) Option {
	return func(c *Controller) { c.now = now }
}

// WithStore overrides the underlying state store.
func WithStore(store Store) Option {
	return func(c *Controller) { c.store = store }
}

// WithHTTPClient overrides the HTTP client used to fetch the JWKS.
func WithHTTPClient(client *http.Client) Option {
	return func(c *Controller) { c.httpClient = client }
}

// Controller enforces the edge rate limit and captcha challenge policy.
type Controller struct {
	cfg              config.RateLimitConfig
	store            Store
	verifier         *Verifier
	trustedProxyHops int
	logger           *slog.Logger
	now              func() time.Time
	httpClient       *http.Client
	enabled          bool

	capacity    float64
	refillPerMs float64
	bucketTTL   time.Duration
	graceTTL    time.Duration
}

// New builds risk control from the gateway configuration. It returns
// ErrDisabled when rateLimit.enabled is false; callers treat a nil controller
// as transparent.
func New(cfg *config.Config, redisClient *redis.Client, logger *slog.Logger, opts ...Option) (*Controller, error) {
	if cfg == nil || !cfg.RateLimit.Enabled {
		return nil, ErrDisabled
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	rl := cfg.RateLimit
	if rl.RequestsPerMinute <= 0 {
		return nil, errors.New("rateLimit.requestsPerMinute must be greater than zero")
	}
	if rl.BurstAllowance < 0 {
		return nil, errors.New("rateLimit.burstAllowance must not be negative")
	}
	// A full minute's quota plus the configured burst lets a normal client
	// load a page with many parallel requests before the sustained rate bites.
	capacity := float64(rl.RequestsPerMinute + rl.BurstAllowance)
	refillPerSecond := float64(rl.RequestsPerMinute) / 60.0
	refillPerMs := refillPerSecond / 1000.0
	bucketTTL := time.Duration(math.Ceil(capacity/refillPerSecond)+60) * time.Second
	graceSeconds := rl.CaptchaGraceSeconds
	if graceSeconds <= 0 {
		graceSeconds = 300
	}
	cookieName := strings.TrimSpace(rl.CaptchaCookieName)
	if cookieName == "" {
		cookieName = DefaultCaptchaCookieName
	}
	rl.CaptchaCookieName = cookieName

	jwksURL := strings.TrimSpace(rl.CaptchaJWKSURL)
	if jwksURL == "" {
		for _, service := range []string{"stargate", "pass", "passport"} {
			if endpoint, ok := cfg.Services[service]; ok && strings.TrimSpace(endpoint.Http) != "" {
				jwksURL = strings.TrimRight(endpoint.Http, "/") + "/.well-known/jwks"
				break
			}
		}
	}
	if jwksURL == "" {
		return nil, ErrJWKSMissing
	}

	c := &Controller{
		cfg:              rl,
		trustedProxyHops: cfg.Proxy.TrustedProxyHops,
		logger:           logger,
		now:              func() time.Time { return time.Now().UTC() },
		enabled:          true,
		capacity:         capacity,
		refillPerMs:      refillPerMs,
		bucketTTL:        bucketTTL,
		graceTTL:         time.Duration(graceSeconds) * time.Second,
	}
	if redisClient != nil {
		c.store = NewRedisStore(redisClient)
	} else {
		c.store = NewMemoryStore()
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{Timeout: 5 * time.Second}
	}
	c.verifier = NewVerifier(jwksURL, rl.CaptchaIssuer, rl.CaptchaAudience, c.httpClient, c.now)
	return c, nil
}

// Enabled reports whether the controller will enforce limits.
func (c *Controller) Enabled() bool { return c != nil && c.enabled }

// Handler wraps the gateway route handler with risk control. Exempt routes pass
// through unchanged.
func (c *Controller) Handler(next gin.HandlerFunc) gin.HandlerFunc {
	if !c.Enabled() {
		return next
	}

	return func(ctx *gin.Context) {
		if isExemptRequest(ctx.Request) {
			next(ctx)
			return
		}

		clientIP := proxy.ResolveClientIP(ctx.Request, c.trustedProxyHops)
		key := clientIP
		now := c.now()
		reqCtx := ctx.Request.Context()

		inGrace, err := c.store.InGrace(reqCtx, key, now)
		if err != nil {
			c.logger.Warn("Risk control grace lookup failed; failing open", "error", err)
			next(ctx)
			return
		}
		if inGrace {
			next(ctx)
			return
		}

		if token := captchaTokenFromRequest(ctx.Request, c.cfg.CaptchaCookieName); token != "" {
			claims, verifyErr := c.verifier.Verify(reqCtx, token)
			if verifyErr == nil && captchaIPMatches(claims.IP, clientIP) {
				ttl := claims.ExpiresAt.Sub(now)
				if ttl < time.Second {
					ttl = time.Second
				}
				fresh, markErr := c.store.MarkCaptchaUsed(reqCtx, claims.ID, ttl, now)
				if markErr != nil {
					c.logger.Warn("Risk control failed to mark captcha token consumed; failing open", "error", markErr)
					fresh = true
				}
				if fresh {
					if err := c.store.GrantGrace(reqCtx, key, c.graceTTL, now); err != nil {
						c.logger.Warn("Risk control failed to grant grace", "error", err)
					}
					if err := c.store.ResetBucket(reqCtx, key); err != nil {
						c.logger.Warn("Risk control failed to reset bucket", "error", err)
					}
					c.logger.Info("Captcha proof accepted; granting grace",
						"client", clientIP, "provider", claims.Provider, "kind", claims.Kind,
						"graceSeconds", int(c.graceTTL.Seconds()))
					next(ctx)
					return
				}
			} else if verifyErr != nil {
				c.logger.Debug("Rejected captcha proof token", "client", clientIP, "error", verifyErr)
			}
		}

		allowed, err := c.store.Take(reqCtx, key, c.capacity, c.refillPerMs, c.bucketTTL, now)
		if err != nil {
			c.logger.Warn("Risk control bucket lookup failed; failing open", "error", err)
			next(ctx)
			return
		}
		if !allowed {
			c.challenge(ctx, clientIP)
			return
		}
		next(ctx)
	}
}

func (c *Controller) challenge(ctx *gin.Context, clientIP string) {
	ctx.Header(HeaderCaptchaRequired, "1")
	ctx.Header(HeaderCaptchaHeader, HeaderCaptchaToken)
	ctx.Header("Cache-Control", "no-store")
	c.logger.Debug("Risk control challenged request", "client", clientIP, "path", ctx.Request.URL.Path)
	apiErr := errs.New(
		CodeCaptchaRequired,
		"Additional verification is required. Complete a captcha and retry with the X-Captcha-Token header.",
		http.StatusLocked,
	)
	apiErr.Meta = gin.H{"captcha_header": HeaderCaptchaToken}
	httpx.Abort(ctx, apiErr)
}

func captchaTokenFromRequest(r *http.Request, cookieName string) string {
	if token := strings.TrimSpace(r.Header.Get(HeaderCaptchaToken)); token != "" {
		return token
	}
	if cookieName == "" {
		cookieName = DefaultCaptchaCookieName
	}
	if cookie, err := r.Cookie(cookieName); err == nil {
		return strings.TrimSpace(cookie.Value)
	}
	return ""
}

func captchaIPMatches(claimed, actual string) bool {
	claimed = strings.TrimSpace(claimed)
	if claimed == "" {
		return true
	}
	if claimed == actual {
		return true
	}
	claimedIP := net.ParseIP(claimed)
	actualIP := net.ParseIP(actual)
	return claimedIP != nil && actualIP != nil && claimedIP.Equal(actualIP)
}

// isExemptRequest keeps public/status and captcha-solving routes outside the
// risk bucket so a challenged client can reach the verification surface that
// unblocks it.
func isExemptRequest(r *http.Request) bool {
	if r.Method == http.MethodOptions {
		return true
	}
	path := r.URL.Path
	switch {
	case path == "/health", strings.HasPrefix(path, "/health/"):
		return true
	case path == "/config/site", path == "/meta", path == "/relays", strings.HasPrefix(path, "/relays/"):
		return true
	case strings.HasPrefix(path, "/.well-known/"), strings.HasPrefix(path, "/swagger/"):
		return true
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	// /stargate/auth/captcha[/...] (and aliases pass/passport), plus the
	// top-level /auth/captcha form.
	if len(parts) >= 3 && parts[1] == "auth" && parts[2] == "captcha" {
		return true
	}
	if len(parts) >= 2 && parts[0] == "auth" && parts[1] == "captcha" {
		return true
	}
	return false
}
