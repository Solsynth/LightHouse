// Package risk implements Blade's edge risk control: a per-client token bucket
// that challenges heavy or bot-like traffic with HTTP 423 and accepts a
// unified captcha proof token to grant a short grace window.
package risk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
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

	// WebsiteCaptchaCallbackPath is the Blade-reserved path on website hosts
	// that turns a managed captcha proof into a first-party cookie for hosts
	// outside the captcha page's cookie domain.
	WebsiteCaptchaCallbackPath = "/__blade/captcha/callback"
)

type requestClass string

const (
	classRead      requestClass = "read"
	classMutation  requestClass = "mutation"
	classChallenge requestClass = "challenge"
)

type bucketLimit struct {
	capacity    float64
	refillPerMs float64
	ttl         time.Duration
}

type requestPolicy struct {
	class         requestClass
	forcedCaptcha bool
	reason        string
}

func newBucketLimit(requestsPerMinute, burstAllowance int) bucketLimit {
	capacity := float64(requestsPerMinute + burstAllowance)
	refillPerSecond := float64(requestsPerMinute) / 60.0
	refillPerMs := refillPerSecond / 1000.0
	ttl := time.Duration(math.Ceil(capacity/refillPerSecond)+60) * time.Second
	return bucketLimit{capacity: capacity, refillPerMs: refillPerMs, ttl: ttl}
}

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

	limits         map[requestClass]bucketLimit
	graceTTL       time.Duration
	websiteHosts   map[string]struct{}
	captchaPageURL *url.URL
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
	if rl.MutationRequestsPerMinute <= 0 {
		return nil, errors.New("rateLimit.mutationRequestsPerMinute must be greater than zero")
	}
	if rl.MutationBurstAllowance < 0 {
		return nil, errors.New("rateLimit.mutationBurstAllowance must not be negative")
	}
	if rl.ChallengeRequestsPerMinute <= 0 {
		return nil, errors.New("rateLimit.challengeRequestsPerMinute must be greater than zero")
	}
	if rl.ChallengeBurstAllowance < 0 {
		return nil, errors.New("rateLimit.challengeBurstAllowance must not be negative")
	}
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
		limits: map[requestClass]bucketLimit{
			classRead:      newBucketLimit(rl.RequestsPerMinute, rl.BurstAllowance),
			classMutation:  newBucketLimit(rl.MutationRequestsPerMinute, rl.MutationBurstAllowance),
			classChallenge: newBucketLimit(rl.ChallengeRequestsPerMinute, rl.ChallengeBurstAllowance),
		},
		graceTTL: time.Duration(graceSeconds) * time.Second,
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

	if len(cfg.Websites.Domains) > 0 {
		c.websiteHosts = make(map[string]struct{}, len(cfg.Websites.Domains))
		for _, site := range cfg.Websites.Domains {
			if host := config.NormalizeWebsiteHost(site.Host); host != "" {
				c.websiteHosts[host] = struct{}{}
			}
		}
		if len(c.websiteHosts) > 0 {
			raw := strings.TrimSpace(cfg.Websites.CaptchaPageURL)
			if raw == "" {
				raw = strings.TrimRight(strings.TrimSpace(cfg.SiteURL), "/") + "/auth/captcha"
			}
			page, parseErr := url.Parse(raw)
			if parseErr != nil || page.Host == "" || (page.Scheme != "http" && page.Scheme != "https") {
				return nil, fmt.Errorf("websites.captchaPageUrl must be an absolute http(s) URL, got %q", raw)
			}
			c.captchaPageURL = page
		}
	}
	return c, nil
}

// Enabled reports whether the controller will enforce limits.
func (c *Controller) Enabled() bool { return c != nil && c.enabled }

// Handler wraps the gateway route handler with risk control. Exempt routes pass
// through unchanged. Reads use the general bucket plus its grace window;
// mutations and auth-challenge opens use their own stricter buckets; factor
// code requests always require a fresh proof.
func (c *Controller) Handler(next gin.HandlerFunc) gin.HandlerFunc {
	if !c.Enabled() {
		return next
	}

	return func(ctx *gin.Context) {
		rawHost := proxy.RequestHost(ctx.Request, c.trustedProxyHops)
		website := c.isWebsiteHost(rawHost)
		if website && ctx.Request.URL.Path == WebsiteCaptchaCallbackPath {
			c.handleWebsiteCaptchaCallback(ctx, rawHost)
			return
		}
		if isExemptRequest(ctx.Request) || c.isCaptchaPageRequest(ctx.Request) {
			next(ctx)
			return
		}

		clientIP := proxy.ResolveClientIP(ctx.Request, c.trustedProxyHops)
		// Website static assets, XHR and API subresources are not captcha
		// gates: redirecting a JS/CSS request to the captcha page would break
		// the page (and the captcha page's own assets). Protect document
		// navigations, which is where a browser can honor a managed redirect.
		if website && !isWebsiteDocumentRequest(ctx.Request) {
			next(ctx)
			return
		}
		now := c.now()
		reqCtx := ctx.Request.Context()
		policy := classifyRiskRequest(ctx.Request)
		token := captchaTokenFromRequest(ctx.Request, c.cfg.CaptchaCookieName)

		if policy.forcedCaptcha {
			if token != "" && c.acceptCaptchaProof(reqCtx, clientIP, token, policy, now) {
				next(ctx)
				return
			}
			c.respondChallenge(ctx, clientIP, rawHost, website, policy.reason)
			return
		}

		if policy.class == classRead {
			inGrace, err := c.store.InGrace(reqCtx, clientIP, now)
			if err != nil {
				c.logger.Warn("Risk control grace lookup failed; failing open", "error", err)
				next(ctx)
				return
			}
			if inGrace {
				next(ctx)
				return
			}
		}

		if token != "" && c.acceptCaptchaProof(reqCtx, clientIP, token, policy, now) {
			next(ctx)
			return
		}

		limit := c.limitFor(policy.class)
		allowed, err := c.store.Take(reqCtx, bucketKeyFor(clientIP, policy.class), limit.capacity, limit.refillPerMs, limit.ttl, now)
		if err != nil {
			c.logger.Warn("Risk control bucket lookup failed; failing open", "error", err)
			next(ctx)
			return
		}
		if !allowed {
			c.respondChallenge(ctx, clientIP, rawHost, website, policy.reason)
			return
		}
		next(ctx)
	}
}

func (c *Controller) handleWebsiteCaptchaCallback(ctx *gin.Context, rawHost string) {
	r := ctx.Request
	clientIP := proxy.ResolveClientIP(r, c.trustedProxyHops)
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	redirect := strings.TrimSpace(r.URL.Query().Get("redirect"))
	ctx.Header("Cache-Control", "no-store")
	if token == "" {
		ctx.String(http.StatusBadRequest, "missing captcha token")
		return
	}
	if !isSafeWebsiteRedirect(redirect) {
		ctx.String(http.StatusBadRequest, "invalid redirect target")
		return
	}
	claims, err := c.verifier.Verify(r.Context(), token)
	if err != nil || !captchaIPMatches(claims.IP, clientIP) {
		c.logger.Debug("Rejected website captcha handoff", "client", clientIP, "error", err)
		ctx.String(http.StatusForbidden, "invalid captcha proof")
		return
	}
	now := c.now()
	maxAge := int(claims.ExpiresAt.Sub(now).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(ctx.Writer, &http.Cookie{
		Name:     c.cfg.CaptchaCookieName,
		Value:    token,
		Path:     "/",
		Expires:  claims.ExpiresAt,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   proxy.RequestScheme(r, c.trustedProxyHops) == "https",
		SameSite: http.SameSiteLaxMode,
	})
	c.logger.Info("Managed captcha handoff set website cookie",
		"client", clientIP, "host", config.NormalizeWebsiteHost(rawHost), "redirect", redirect)
	ctx.Redirect(http.StatusFound, redirect)
}

func isSafeWebsiteRedirect(raw string) bool {
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return false
	}
	if strings.ContainsAny(raw, "\\\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && !u.IsAbs() && u.Host == ""
}

func (c *Controller) limitFor(class requestClass) bucketLimit {
	if limit, ok := c.limits[class]; ok {
		return limit
	}
	return c.limits[classRead]
}

func bucketKeyFor(clientIP string, class requestClass) string {
	if class == classRead {
		// Keep the established read-bucket key shape for rolling upgrades.
		return clientIP
	}
	return clientIP + "|" + string(class)
}

func (c *Controller) acceptCaptchaProof(
	reqCtx context.Context,
	clientIP, token string,
	policy requestPolicy,
	now time.Time,
) bool {
	claims, verifyErr := c.verifier.Verify(reqCtx, token)
	if verifyErr != nil {
		c.logger.Debug("Rejected captcha proof token", "client", clientIP, "error", verifyErr)
		return false
	}
	if !captchaIPMatches(claims.IP, clientIP) {
		c.logger.Debug("Rejected captcha proof token", "client", clientIP, "error", "IP mismatch")
		return false
	}
	ttl := claims.ExpiresAt.Sub(now)
	if ttl < time.Second {
		ttl = time.Second
	}
	fresh, markErr := c.store.MarkCaptchaUsed(reqCtx, claims.ID, ttl, now)
	if markErr != nil {
		c.logger.Warn("Risk control failed to mark captcha token consumed; failing open", "error", markErr)
		fresh = true
	}
	if !fresh {
		return false
	}
	if err := c.store.ResetBucket(reqCtx, bucketKeyFor(clientIP, policy.class)); err != nil {
		c.logger.Warn("Risk control failed to reset bucket", "error", err)
	}
	if err := c.store.GrantGrace(reqCtx, clientIP, c.graceTTL, now); err != nil {
		c.logger.Warn("Risk control failed to grant grace", "error", err)
	}
	c.logger.Info("Captcha proof accepted; granting grace",
		"client", clientIP, "provider", claims.Provider, "kind", claims.Kind,
		"policy", policy.class, "reason", policy.reason,
		"graceSeconds", int(c.graceTTL.Seconds()))
	return true
}

func (c *Controller) respondChallenge(ctx *gin.Context, clientIP, rawHost string, website bool, reason string) {
	if website && c.captchaPageURL != nil {
		c.redirectToCaptcha(ctx, clientIP, rawHost, reason)
		return
	}
	c.challenge(ctx, clientIP, reason)
}

func (c *Controller) isWebsiteHost(host string) bool {
	if len(c.websiteHosts) == 0 {
		return false
	}
	_, ok := c.websiteHosts[config.NormalizeWebsiteHost(host)]
	return ok
}

func (c *Controller) isCaptchaPageRequest(r *http.Request) bool {
	if c.captchaPageURL == nil {
		return false
	}
	path := strings.TrimRight(r.URL.Path, "/")
	if path == "" {
		path = "/"
	}
	target := strings.TrimRight(c.captchaPageURL.Path, "/")
	if target == "" {
		target = "/"
	}
	return path == target || (target != "/" && strings.HasPrefix(path, target+"/"))
}

// isWebsiteDocumentRequest distinguishes a browser page navigation from its
// subresource loads. Plain test/tool GETs without content negotiation count as
// navigations so website protection is easy to exercise.
func isWebsiteDocumentRequest(r *http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Mode"))) {
	case "navigate":
		return true
	}
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Dest"))) {
	case "document", "iframe":
		return true
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	if accept == "" {
		return r.Method == http.MethodGet || r.Method == http.MethodHead
	}
	return strings.Contains(accept, "text/html")
}

// redirectToCaptcha sends a browser navigation on a protected website to the
// hosted captcha page as a middle page. The captcha page returns here in
// managed mode with a cookie instead of appending ?captcha_tk to the URL.
func (c *Controller) redirectToCaptcha(ctx *gin.Context, clientIP, rawHost, reason string) {
	host := strings.TrimSpace(rawHost)
	if host == "" {
		host = ctx.Request.Host
	}
	scheme := proxy.RequestScheme(ctx.Request, c.trustedProxyHops)
	if scheme == "" {
		scheme = "http"
	}
	original := scheme + "://" + host + ctx.Request.URL.RequestURI()
	target := *c.captchaPageURL
	query := target.Query()
	query.Set("redirect_uri", original)
	query.Set("mode", "managed")
	target.RawQuery = query.Encode()

	ctx.Header(HeaderCaptchaRequired, "1")
	ctx.Header("Cache-Control", "no-store")
	c.logger.Info("Risk control redirecting website request to captcha",
		"client", clientIP, "host", host, "path", ctx.Request.URL.Path, "reason", reason)
	ctx.Redirect(http.StatusFound, target.String())
}

func (c *Controller) challenge(ctx *gin.Context, clientIP, reason string) {
	ctx.Header(HeaderCaptchaRequired, "1")
	ctx.Header(HeaderCaptchaHeader, HeaderCaptchaToken)
	ctx.Header("Cache-Control", "no-store")
	c.logger.Debug("Risk control challenged request",
		"client", clientIP, "path", ctx.Request.URL.Path,
		"method", ctx.Request.Method, "reason", reason)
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

// classifyRiskRequest picks the strictest applicable policy for a request.
// Auth paths can be reached as /<service>/auth/... through Blade or /auth/...
// when mounted at the edge.
func classifyRiskRequest(r *http.Request) requestPolicy {
	auth := authSubpath(r.URL.Path)
	if isFactorCodeRequest(r.Method, auth) {
		return requestPolicy{
			class:         classMutation,
			forcedCaptcha: true,
			reason:        "factor_code",
		}
	}
	if isChallengeOpenRequest(r.Method, auth) {
		return requestPolicy{class: classChallenge, reason: "challenge_open"}
	}
	if isMutatingMethod(r.Method) {
		return requestPolicy{class: classMutation, reason: "mutation"}
	}
	return requestPolicy{class: classRead, reason: "read"}
}

func authSubpath(path string) []string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 2 && parts[1] == "auth" {
		return parts[2:]
	}
	if len(parts) >= 1 && parts[0] == "auth" {
		return parts[1:]
	}
	return nil
}

// isFactorCodeRequest matches POST /auth/challenge/{id}/factors/{factorId},
// the endpoint that sends email/SMS factor codes and other side effects.
func isFactorCodeRequest(method string, auth []string) bool {
	if method != http.MethodPost || len(auth) != 4 {
		return false
	}
	return auth[0] == "challenge" && auth[1] != "" &&
		auth[2] == "factors" && auth[3] != ""
}

// isChallengeOpenRequest matches the endpoints that create an auth challenge:
// the main challenge, QR login, passkey assertion starts, and sudo challenges.
func isChallengeOpenRequest(method string, auth []string) bool {
	if method != http.MethodPost || len(auth) == 0 {
		return false
	}
	switch {
	case len(auth) == 1 && auth[0] == "challenge":
		return true
	case len(auth) == 1 && auth[0] == "sudo":
		return true
	case len(auth) == 2 && auth[0] == "qr" && auth[1] == "generate":
		return true
	case len(auth) == 2 && auth[0] == "passkey" && auth[1] == "start":
		return true
	case len(auth) == 4 && auth[0] == "challenge" && auth[2] == "passkey" && auth[3] == "start":
		return true
	}
	return false
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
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
	// The hosted captcha page reads /auth/sign-in/config to validate its
	// managed redirect target; it must work while the client is challenged.
	if len(parts) >= 4 && parts[1] == "auth" && parts[2] == "sign-in" && parts[3] == "config" {
		return true
	}
	if len(parts) >= 3 && parts[0] == "auth" && parts[1] == "sign-in" && parts[2] == "config" {
		return true
	}
	return false
}
