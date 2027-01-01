package risk

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"

	"srv.solsynth.dev/sosys/gateway/config"
)

const (
	testIssuer   = "https://api.example"
	testAudience = "https://app.example"
	testClientIP = "203.0.113.9"
)

type testSigner struct {
	key *rsa.PrivateKey
}

func newTestSigner(t *testing.T) (testSigner, *httptest.Server) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	modulus := key.PublicKey.N.FillBytes(make([]byte, key.PublicKey.Size()))
	exp := big.NewInt(int64(key.PublicKey.E)).Bytes()
	doc := map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"kid": "test-key",
			"n":   base64.RawURLEncoding.EncodeToString(modulus),
			"e":   base64.RawURLEncoding.EncodeToString(exp),
		}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(srv.Close)
	return testSigner{key: key}, srv
}

func (s testSigner) token(t *testing.T, mutate func(jwt.MapClaims)) string {
	t.Helper()
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"type":     "captcha",
		"jti":      "captcha-" + now.Format("150405.000000"),
		"provider": "cap",
		"kind":     "pow",
		"iss":      testIssuer,
		"aud":      testAudience,
		"iat":      now.Unix(),
		"nbf":      now.Unix(),
		"exp":      now.Add(10 * time.Minute).Unix(),
	}
	if mutate != nil {
		mutate(claims)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "solar-network"
	signed, err := tok.SignedString(s.key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func testConfig(jwksURL string) *config.Config {
	return &config.Config{
		Services: config.ServicesConfig{
			"stargate": {Http: "http://stargate.invalid"},
		},
		RateLimit: config.RateLimitConfig{
			Enabled:                    true,
			RequestsPerMinute:          1,
			BurstAllowance:             0,
			MutationRequestsPerMinute:  1,
			MutationBurstAllowance:     0,
			ChallengeRequestsPerMinute: 1,
			ChallengeBurstAllowance:    0,
			CaptchaGraceSeconds:        60,
			CaptchaJWKSURL:             jwksURL,
			CaptchaIssuer:              testIssuer,
			CaptchaAudience:            testAudience,
			CaptchaCookieName:          "CaptchaToken",
		},
	}
}

func testRequest(method, path string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = testClientIP + ":4321"
	return req
}

func newTestRouter(t *testing.T, controller *Controller) (*gin.Engine, *int) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	calls := 0
	r := gin.New()
	r.NoRoute(controller.Handler(func(c *gin.Context) {
		calls++
		c.Status(http.StatusOK)
	}))
	return r, &calls
}

func TestRiskLimitChallengesWith423AndValidTokenGrantsGrace(t *testing.T) {
	signer, jwks := newTestSigner(t)
	now := time.Now().UTC()
	controller, err := New(testConfig(jwks.URL), nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, calls := newTestRouter(t, controller)

	// First request spends the only token.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusOK {
		t.Fatalf("first request status = %d body = %s", rec.Code, rec.Body.String())
	}

	// Second request is challenged with 423 and points at the header.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusLocked {
		t.Fatalf("second request status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get(HeaderCaptchaRequired) != "1" {
		t.Fatalf("missing %s challenge header", HeaderCaptchaRequired)
	}
	if rec.Header().Get(HeaderCaptchaHeader) != HeaderCaptchaToken {
		t.Fatalf("%s = %q", HeaderCaptchaHeader, rec.Header().Get(HeaderCaptchaHeader))
	}
	if !strings.Contains(rec.Body.String(), CodeCaptchaRequired) {
		t.Fatalf("challenge body = %s", rec.Body.String())
	}

	// An invalid token does not bypass the challenge.
	rec = httptest.NewRecorder()
	req := testRequest(http.MethodGet, "/sphere/feed")
	req.Header.Set(HeaderCaptchaToken, "not-a-jwt")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusLocked {
		t.Fatalf("invalid token status = %d", rec.Code)
	}

	// A valid unified token from the header is accepted and opens a grace
	// window even though the bucket is empty.
	token := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	rec = httptest.NewRecorder()
	req = testRequest(http.MethodGet, "/sphere/feed")
	req.Header.Set(HeaderCaptchaToken, token)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token status = %d body = %s", rec.Code, rec.Body.String())
	}

	// Ten seconds later the bucket has refilled less than one token, yet the
	// grace window still lets the client through without a token.
	now = now.Add(10 * time.Second)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusOK {
		t.Fatalf("grace request status = %d body = %s", rec.Code, rec.Body.String())
	}

	// After grace expires, the bucket no longer covers back-to-back requests.
	now = now.Add(55 * time.Second) // 65s total; bucket refilled to capacity 1
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusOK {
		t.Fatalf("post-grace first status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusLocked {
		t.Fatalf("post-grace second status = %d, want 423", rec.Code)
	}

	// Replaying the consumed token after grace does not open a second grace
	// window: with the bucket empty the request stays challenged.
	rec = httptest.NewRecorder()
	req = testRequest(http.MethodGet, "/sphere/feed")
	req.Header.Set(HeaderCaptchaToken, token)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusLocked {
		t.Fatalf("replayed token status = %d, want 423", rec.Code)
	}
	if *calls == 0 {
		t.Fatal("next handler was never called")
	}
}

func TestRiskAcceptsCaptchaCookieAndRejectsWrongIP(t *testing.T) {
	signer, jwks := newTestSigner(t)
	now := time.Now().UTC()
	controller, err := New(testConfig(jwks.URL), nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	// Spend the bucket.
	router.ServeHTTP(httptest.NewRecorder(), testRequest(http.MethodGet, "/drive/files"))

	// A token bound to another IP is rejected.
	other := signer.token(t, func(c jwt.MapClaims) { c["ip"] = "198.51.100.7" })
	rec := httptest.NewRecorder()
	req := testRequest(http.MethodGet, "/drive/files")
	req.Header.Set(HeaderCaptchaToken, other)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusLocked {
		t.Fatalf("wrong IP token status = %d, want 423", rec.Code)
	}

	// A valid token delivered by the browser cookie is accepted.
	cookieToken := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	rec = httptest.NewRecorder()
	req = testRequest(http.MethodGet, "/drive/files")
	req.AddCookie(&http.Cookie{Name: "CaptchaToken", Value: cookieToken})
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie token status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestRiskRejectsMalformedExpiredAndWrongTypeTokens(t *testing.T) {
	signer, jwks := newTestSigner(t)
	now := time.Now().UTC()
	controller, err := New(testConfig(jwks.URL), nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)
	router.ServeHTTP(httptest.NewRecorder(), testRequest(http.MethodGet, "/sphere/feed"))

	cases := map[string]string{
		"expired": signer.token(t, func(c jwt.MapClaims) {
			c["iat"] = now.Add(-time.Hour).Unix()
			c["nbf"] = now.Add(-time.Hour).Unix()
			c["exp"] = now.Add(-time.Minute).Unix()
		}),
		"wrong type":       signer.token(t, func(c jwt.MapClaims) { c["type"] = "user" }),
		"wrong issuer":     signer.token(t, func(c jwt.MapClaims) { c["iss"] = "https://evil.example" }),
		"wrong audience":   signer.token(t, func(c jwt.MapClaims) { c["aud"] = "https://other.example" }),
		"missing provider": signer.token(t, func(c jwt.MapClaims) { delete(c, "provider") }),
	}
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := testRequest(http.MethodGet, "/sphere/feed")
			req.Header.Set(HeaderCaptchaToken, token)
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusLocked {
				t.Fatalf("status = %d, want 423", rec.Code)
			}
		})
	}
}

func TestRiskExemptsCaptchaAndPublicRoutes(t *testing.T) {
	_, jwks := newTestSigner(t)
	now := time.Now().UTC()
	controller, err := New(testConfig(jwks.URL), nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	exempt := []struct{ method, path string }{
		{http.MethodGet, "/stargate/auth/captcha"},
		{http.MethodPost, "/stargate/auth/captcha/verify"},
		{http.MethodGet, "/pass/auth/captcha"},
		{http.MethodGet, "/auth/captcha"},
		{http.MethodGet, "/stargate/auth/sign-in/config"},
		{http.MethodGet, "/pass/auth/sign-in/config"},
		{http.MethodGet, "/auth/sign-in/config"},
		{http.MethodGet, "/health"},
		{http.MethodGet, "/.well-known/jwks"},
		{http.MethodGet, "/config/site"},
		{http.MethodOptions, "/sphere/feed"},
	}
	for _, tc := range exempt {
		for range 5 {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, testRequest(tc.method, tc.path))
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d, want 200", tc.method, tc.path, rec.Code)
			}
		}
	}
}

func TestRiskRedisStoreSharesBucketAndGrace(t *testing.T) {
	signer, jwks := newTestSigner(t)
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cfg := testConfig(jwks.URL)
	controller, err := New(cfg, client, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusOK {
		t.Fatalf("first status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusLocked {
		t.Fatalf("second status = %d, want 423", rec.Code)
	}
	token := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	rec = httptest.NewRecorder()
	req := testRequest(http.MethodGet, "/sphere/feed")
	req.Header.Set(HeaderCaptchaToken, token)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("token status = %d body = %s", rec.Code, rec.Body.String())
	}
	// Second controller on the same Redis sees the grace granted by the first.
	other, err := New(cfg, client, nil)
	if err != nil {
		t.Fatalf("New second: %v", err)
	}
	router2, _ := newTestRouter(t, other)
	rec = httptest.NewRecorder()
	router2.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
	if rec.Code != http.StatusOK {
		t.Fatalf("shared grace status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestRiskMutationBucketIsStricterAndReadGraceDoesNotBypassIt(t *testing.T) {
	signer, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.RateLimit.RequestsPerMinute = 60
	cfg.RateLimit.BurstAllowance = 5
	cfg.RateLimit.MutationRequestsPerMinute = 1
	cfg.RateLimit.MutationBurstAllowance = 0
	now := time.Now().UTC()
	controller, err := New(cfg, nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	// Reads have their own larger bucket and can burst well past writes.
	for range 10 {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, testRequest(http.MethodGet, "/sphere/feed"))
		if rec.Code != http.StatusOK {
			t.Fatalf("read status = %d, want 200", rec.Code)
		}
	}

	// The first POST spends the single mutation token; the second challenges,
	// even though reads are nowhere near their limit.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodPost, "/sphere/posts"))
	if rec.Code != http.StatusOK {
		t.Fatalf("first POST status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodPost, "/sphere/posts"))
	if rec.Code != http.StatusLocked {
		t.Fatalf("second POST status = %d body = %s, want 423", rec.Code, rec.Body.String())
	}
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		// Each method shares the mutation bucket, so it stays challenged.
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, testRequest(method, "/sphere/posts/1"))
		if rec.Code != http.StatusLocked {
			t.Fatalf("%s status = %d, want 423", method, rec.Code)
		}
	}

	// Solving the captcha with the read bucket is not enough to open a grace
	// window for mutations: a fresh proof must reset the mutation bucket.
	readToken := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	rec = httptest.NewRecorder()
	req := testRequest(http.MethodGet, "/sphere/feed")
	req.Header.Set(HeaderCaptchaToken, readToken)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("read with token status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodPost, "/sphere/posts"))
	if rec.Code != http.StatusLocked {
		t.Fatalf("POST during read grace status = %d, want 423", rec.Code)
	}

	// A fresh proof on the mutation request resets the mutation bucket and
	// clears that request; the next mutation counts against the reset bucket.
	mutationToken := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	rec = httptest.NewRecorder()
	req = testRequest(http.MethodPost, "/sphere/posts")
	req.Header.Set(HeaderCaptchaToken, mutationToken)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST with fresh token status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodPost, "/sphere/posts"))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST right after reset status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodPost, "/sphere/posts"))
	if rec.Code != http.StatusLocked {
		t.Fatalf("POST after reset bucket status = %d, want 423", rec.Code)
	}
}

func TestRiskChallengeOpenBucketAsksAfterTooManyOpens(t *testing.T) {
	_, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.RateLimit.RequestsPerMinute = 60
	cfg.RateLimit.MutationRequestsPerMinute = 60
	cfg.RateLimit.ChallengeRequestsPerMinute = 1
	cfg.RateLimit.ChallengeBurstAllowance = 0
	now := time.Now().UTC()
	controller, err := New(cfg, nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	// First challenge open passes, then every login challenge-opening endpoint
	// shares the exhausted bucket: main challenge, QR generate, and passkey
	// assertion starts. Sudo opens are exempt and keep passing.
	cases := []struct {
		path string
		want int
	}{
		{"/stargate/auth/challenge", http.StatusOK},
		{"/stargate/auth/challenge", http.StatusLocked},
		{"/passport/auth/qr/generate", http.StatusLocked},
		{"/stargate/auth/passkey/start", http.StatusLocked},
		{"/stargate/auth/challenge/ch-1/passkey/start", http.StatusLocked},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, testRequest(http.MethodPost, tc.path))
		if rec.Code != tc.want {
			t.Fatalf("POST %s status = %d body = %s, want %d", tc.path, rec.Code, rec.Body.String(), tc.want)
		}
	}

	// Elevation ("sudo") opens are exempt: no bucket, no captcha challenge.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodPost, "/stargate/auth/sudo"))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /stargate/auth/sudo status = %d body = %s, want 200 (sudo opens are exempt)", rec.Code, rec.Body.String())
	}
}

func TestRiskFactorCodeAlwaysRequiresFreshCaptchaProof(t *testing.T) {
	signer, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.RateLimit.RequestsPerMinute = 60
	cfg.RateLimit.MutationRequestsPerMinute = 60
	cfg.RateLimit.ChallengeRequestsPerMinute = 60
	now := time.Now().UTC()
	controller, err := New(cfg, nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	factorCodePOST := func(path string, token string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		req := testRequest(http.MethodPost, path)
		if token != "" {
			req.Header.Set(HeaderCaptchaToken, token)
		}
		router.ServeHTTP(rec, req)
		return rec.Code
	}

	// Even with full buckets and a read grace window, requesting a factor code
	// without a proof is challenged (including service aliases).
	readToken := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	rec := httptest.NewRecorder()
	req := testRequest(http.MethodGet, "/sphere/feed")
	req.Header.Set(HeaderCaptchaToken, readToken)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("read token status = %d", rec.Code)
	}
	for _, path := range []string{
		"/stargate/auth/challenge/ch-1/factors/f-1",
		"/passport/auth/challenge/ch-1/factors/f-1",
		"/auth/challenge/ch-1/factors/f-1",
	} {
		if got := factorCodePOST(path, ""); got != http.StatusLocked {
			t.Fatalf("factor code %s without token = %d, want 423", path, got)
		}
	}

	// A fresh proof allows exactly one request; replaying it is challenged
	// again even though the buckets are full.
	token := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	if got := factorCodePOST("/stargate/auth/challenge/ch-1/factors/f-1", token); got != http.StatusOK {
		t.Fatalf("factor code with fresh token = %d, want 200", got)
	}
	if got := factorCodePOST("/stargate/auth/challenge/ch-1/factors/f-1", token); got != http.StatusLocked {
		t.Fatalf("factor code with replayed token = %d, want 423", got)
	}

	// A GET to the challenge itself is not a factor-code request and stays on
	// the normal read path.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, testRequest(http.MethodGet, "/stargate/auth/challenge/ch-1/factors"))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET factors status = %d, want 200", rec.Code)
	}
}

func TestRiskWebsiteNavigationRedirectsToManagedCaptcha(t *testing.T) {
	signer, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.SiteURL = "https://id.example.com"
	cfg.Proxy.TrustedProxyHops = 1
	cfg.RateLimit.RequestsPerMinute = 1
	cfg.RateLimit.BurstAllowance = 0
	cfg.Websites.Domains = []config.WebsiteDomain{
		{Host: "solian.example", Service: "stargate"},
	}
	now := time.Now().UTC()
	controller, err := New(cfg, nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	// Asset/subresource loads on a website skip the captcha gate and do not
	// consume the navigation bucket.
	asset := testRequest(http.MethodGet, "/assets/app.js")
	asset.Host = "solian.example"
	asset.Header.Set("Accept", "*/*")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, asset)
	if rec.Code != http.StatusOK {
		t.Fatalf("asset status = %d, want 200", rec.Code)
	}

	// The captcha page itself stays reachable even when the bucket is empty.
	captchaPage := testRequest(http.MethodGet, "/auth/captcha?redirect_uri=https%3A%2F%2Fsolian.example%2F")
	captchaPage.Host = "solian.example"
	captchaPage.Header.Set("Accept", "text/html")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, captchaPage)
	if rec.Code != http.StatusOK {
		t.Fatalf("captcha page status = %d, want 200", rec.Code)
	}

	// First document navigation passes; the next one is redirected to the
	// managed captcha middle page with the original URL preserved.
	first := testRequest(http.MethodGet, "/feed")
	first.Host = "solian.example"
	first.Header.Set("Accept", "text/html,application/xhtml+xml")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, first)
	if rec.Code != http.StatusOK {
		t.Fatalf("first navigation status = %d body = %s", rec.Code, rec.Body.String())
	}

	second := testRequest(http.MethodGet, "/page?x=1")
	second.Host = "solian.example"
	second.Header.Set("Accept", "text/html")
	second.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, second)
	if rec.Code != http.StatusFound {
		t.Fatalf("challenged navigation status = %d body = %s, want 302", rec.Code, rec.Body.String())
	}
	if rec.Header().Get(HeaderCaptchaRequired) != "1" {
		t.Fatalf("%s = %q, want 1", HeaderCaptchaRequired, rec.Header().Get(HeaderCaptchaRequired))
	}
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("Location: %v", err)
	}
	if location.Scheme != "https" || location.Host != "id.example.com" || location.Path != "/auth/captcha" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	if location.Query().Get("mode") != "managed" {
		t.Fatalf("Location mode = %q, want managed", location.Query().Get("mode"))
	}
	if got := location.Query().Get("redirect_uri"); got != "https://solian.example/page?x=1" {
		t.Fatalf("Location redirect_uri = %q", got)
	}

	// A valid unified proof in the CaptchaToken cookie passes the website and
	// opens the normal read grace window.
	token := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	retry := testRequest(http.MethodGet, "/page?x=1")
	retry.Host = "solian.example"
	retry.Header.Set("Accept", "text/html")
	retry.AddCookie(&http.Cookie{Name: "CaptchaToken", Value: token})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, retry)
	if rec.Code != http.StatusOK {
		t.Fatalf("navigation with captcha cookie status = %d body = %s", rec.Code, rec.Body.String())
	}
	next := testRequest(http.MethodGet, "/page")
	next.Host = "solian.example"
	next.Header.Set("Accept", "*/*")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, next)
	if rec.Code != http.StatusOK {
		t.Fatalf("follow-up website request status = %d", rec.Code)
	}
}

func TestRiskWebsiteCaptchaPageValidation(t *testing.T) {
	_, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.Websites.Domains = []config.WebsiteDomain{{Host: "solian.example", Upstream: "http://web.invalid"}}
	cfg.Websites.CaptchaPageURL = "not-a-url"
	if _, err := New(cfg, nil, nil); err == nil {
		t.Fatal("New accepted an invalid websites.captchaPageUrl")
	}
	cfg.SiteURL = "https://id.example.com/"
	cfg.Websites.CaptchaPageURL = ""
	controller, err := New(cfg, nil, nil)
	if err != nil {
		t.Fatalf("New with siteUrl fallback: %v", err)
	}
	if controller.captchaPageURL == nil || controller.captchaPageURL.String() != "https://id.example.com/auth/captcha" {
		t.Fatalf("captchaPageURL = %v", controller.captchaPageURL)
	}
}

func TestRiskNewConfigErrors(t *testing.T) {
	cfg := testConfig("")
	cfg.RateLimit.Enabled = false
	if _, err := New(cfg, nil, nil); err != ErrDisabled {
		t.Fatalf("disabled error = %v, want ErrDisabled", err)
	}
	cfg.RateLimit.Enabled = true
	cfg.Services = nil
	if _, err := New(cfg, nil, nil); err != ErrJWKSMissing {
		t.Fatalf("missing JWKS error = %v, want ErrJWKSMissing", err)
	}
	// Derives the JWKS URL from the stargate service endpoint.
	cfg.Services = config.ServicesConfig{"stargate": {Http: "http://stargate:5000/"}}
	c, err := New(cfg, nil, nil)
	if err != nil {
		t.Fatalf("derived JWKS New: %v", err)
	}
	if c.verifier.jwksURL != "http://stargate:5000/.well-known/jwks" {
		t.Fatalf("jwksURL = %q", c.verifier.jwksURL)
	}
}

func TestMemoryStoreMarkUsedIsSingleUse(t *testing.T) {
	store := NewMemoryStore()
	now := time.Now()
	first, err := store.MarkCaptchaUsed(context.Background(), "jti-1", time.Minute, now)
	if err != nil || !first {
		t.Fatalf("first MarkCaptchaUsed = %v, %v", first, err)
	}
	second, err := store.MarkCaptchaUsed(context.Background(), "jti-1", time.Minute, now.Add(time.Second))
	if err != nil || second {
		t.Fatalf("second MarkCaptchaUsed = %v, %v", second, err)
	}
	third, err := store.MarkCaptchaUsed(context.Background(), "jti-1", time.Minute, now.Add(2*time.Minute))
	if err != nil || !third {
		t.Fatalf("expired jti MarkCaptchaUsed = %v, %v", third, err)
	}
}

func TestRiskManagedWebsiteHandoffSetsFirstPartyCookie(t *testing.T) {
	signer, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.Websites.CaptchaPageURL = "https://id.example/auth/captcha"
	cfg.Websites.Domains = []config.WebsiteDomain{{Host: "src.example"}}
	controller, err := New(cfg, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)
	token := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })

	rec := httptest.NewRecorder()
	req := testRequest(http.MethodGet, WebsiteCaptchaCallbackPath+"?token="+url.QueryEscape(token)+"&redirect="+url.QueryEscape("/projects/1?tab=diff"))
	req.Host = "src.example"
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("callback status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/projects/1?tab=diff" {
		t.Fatalf("callback Location = %q", got)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "CaptchaToken" || cookies[0].Value != token {
		t.Fatalf("callback cookies = %+v", cookies)
	}
	if !cookies[0].HttpOnly || cookies[0].Domain != "" {
		t.Fatalf("callback cookie should be HttpOnly host-only: %+v", cookies[0])
	}

	// The browser follows back to src.example with the first-party cookie; the
	// normal proof path consumes it and opens read grace.
	rec = httptest.NewRecorder()
	req = testRequest(http.MethodGet, "/projects/1?tab=diff")
	req.Host = "src.example"
	req.AddCookie(cookies[0])
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie request status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = testRequest(http.MethodGet, "/projects/2")
	req.Host = "src.example"
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("grace request status = %d", rec.Code)
	}
}

func TestRiskManagedWebsiteHandoffRejectsBadInputs(t *testing.T) {
	signer, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.Websites.CaptchaPageURL = "https://id.example/auth/captcha"
	cfg.Websites.Domains = []config.WebsiteDomain{{Host: "src.example"}}
	controller, err := New(cfg, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)
	token := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })

	for _, tc := range []struct {
		name   string
		query  string
		status int
	}{
		{"missing token", "redirect=%2Fok", http.StatusBadRequest},
		{"open redirect", "token=" + url.QueryEscape(token) + "&redirect=" + url.QueryEscape("//evil.example/path"), http.StatusBadRequest},
		{"backslash redirect", "token=" + url.QueryEscape(token) + "&redirect=" + url.QueryEscape("/\\evil.example"), http.StatusBadRequest},
		{"bad token", "token=not-a-jwt&redirect=%2Fok", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := testRequest(http.MethodGet, WebsiteCaptchaCallbackPath+"?"+tc.query)
			req.Host = "src.example"
			router.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d body = %s", rec.Code, tc.status, rec.Body.String())
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Fatalf("rejected callback set cookies: %+v", rec.Result().Cookies())
			}
		})
	}
}

func TestRiskWebsiteRiskLevelsAdjustPerSiteBuckets(t *testing.T) {
	_, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.RateLimit.RequestsPerMinute = 4
	cfg.RateLimit.BurstAllowance = 0
	cfg.SiteURL = "https://id.example.com"
	cfg.Websites.Domains = []config.WebsiteDomain{
		{Host: "strict.example", Upstream: "http://web.invalid", Risk: "strict"},
		{Host: "low.example", Upstream: "http://web.invalid", Risk: "low"},
	}
	now := time.Now().UTC()
	controller, err := New(cfg, nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	nav := func(host, path string) *httptest.ResponseRecorder {
		req := testRequest(http.MethodGet, path)
		req.Host = host
		req.Header.Set("Accept", "text/html")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// strict: base capacity 4 * 0.25 = 1. First navigation passes, second is
	// managed-redirected.
	if rec := nav("strict.example", "/one"); rec.Code != http.StatusOK {
		t.Fatalf("strict first status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec := nav("strict.example", "/two"); rec.Code != http.StatusFound {
		t.Fatalf("strict second status = %d body = %s, want 302", rec.Code, rec.Body.String())
	}

	// low: base capacity 4 * 2 = 8. Several navigations pass without a captcha
	// and the strict site's exhausted bucket does not affect it.
	for i := range 6 {
		if rec := nav("low.example", "/page"); rec.Code != http.StatusOK {
			t.Fatalf("low navigation %d status = %d body = %s", i, rec.Code, rec.Body.String())
		}
	}
}

func TestRiskWebsiteAlwaysRulesRequireCaptchaPerScopedGrace(t *testing.T) {
	signer, jwks := newTestSigner(t)
	cfg := testConfig(jwks.URL)
	cfg.RateLimit.RequestsPerMinute = 100
	cfg.RateLimit.BurstAllowance = 0
	cfg.SiteURL = "https://id.example.com"
	cfg.Websites.Domains = []config.WebsiteDomain{{
		Host:     "src.example",
		Upstream: "http://web.invalid",
		Risk:     "high",
		RiskRules: []config.WebsiteRiskRule{
			{Path: "/compare", Prefix: true, Risk: "always"},
			{Path: `^/[^/]+/[^/]+/compare(/|$)`, Regex: true, Risk: "always"},
		},
	}}
	now := time.Now().UTC()
	controller, err := New(cfg, nil, nil, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	router, _ := newTestRouter(t, controller)

	nav := func(path, accept string, token string) *httptest.ResponseRecorder {
		req := testRequest(http.MethodGet, path)
		req.Host = "src.example"
		req.Header.Set("Accept", accept)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "CaptchaToken", Value: token})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Even with a full bucket, an always-guarded page is redirected to the
	// managed captcha page.
	rec := nav("/compare/one", "text/html", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("compare without proof status = %d body = %s, want 302", rec.Code, rec.Body.String())
	}
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || location.Query().Get("mode") != "managed" {
		t.Fatalf("managed Location = %q (%v)", rec.Header().Get("Location"), err)
	}

	// Non-document requests to the same guarded path are rejected with a JSON
	// risk challenge instead of an HTML redirect.
	if rec := nav("/compare/diff", "application/json", ""); rec.Code != http.StatusLocked {
		t.Fatalf("compare XHR without proof status = %d body = %s, want 423", rec.Code, rec.Body.String())
	}

	// Regex rule covers Gitea's /{owner}/{repo}/compare/... paths.
	if rec := nav("/acme/forge/compare/main...feature", "text/html", ""); rec.Code != http.StatusFound {
		t.Fatalf("gitea compare without proof status = %d body = %s, want 302", rec.Code, rec.Body.String())
	}

	// A fresh proof passes and opens only the rule's scoped grace window.
	token := signer.token(t, func(c jwt.MapClaims) { c["ip"] = testClientIP })
	if rec := nav("/acme/forge/compare/main...feature", "text/html", token); rec.Code != http.StatusOK {
		t.Fatalf("compare with proof status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec := nav("/acme/forge/compare/other", "text/html", ""); rec.Code != http.StatusOK {
		t.Fatalf("compare within scoped grace status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec := nav("/acme/forge/compare/diff", "application/json", ""); rec.Code != http.StatusOK {
		t.Fatalf("compare XHR within scoped grace status = %d body = %s", rec.Code, rec.Body.String())
	}

	// After the grace window expires the guarded page demands a new proof.
	now = now.Add(61 * time.Second)
	if rec := nav("/compare/other", "text/html", ""); rec.Code != http.StatusFound {
		t.Fatalf("compare after grace status = %d body = %s, want 302", rec.Code, rec.Body.String())
	}
}

func TestRiskWebsiteRiskConfigValidation(t *testing.T) {
	_, jwks := newTestSigner(t)
	cases := []struct {
		name string
		site config.WebsiteDomain
	}{
		{"invalid level", config.WebsiteDomain{Host: "bad.example", Risk: "extreme"}},
		{"invalid rule level", config.WebsiteDomain{Host: "bad.example", RiskRules: []config.WebsiteRiskRule{{Path: "/x", Risk: "extreme"}}}},
		{"empty rule path", config.WebsiteDomain{Host: "bad.example", RiskRules: []config.WebsiteRiskRule{{Risk: "always"}}}},
		{"relative path", config.WebsiteDomain{Host: "bad.example", RiskRules: []config.WebsiteRiskRule{{Path: "compare", Risk: "always"}}}},
		{"bad regex", config.WebsiteDomain{Host: "bad.example", RiskRules: []config.WebsiteRiskRule{{Path: "(", Regex: true, Risk: "always"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(jwks.URL)
			cfg.SiteURL = "https://id.example.com"
			cfg.Websites.Domains = []config.WebsiteDomain{tc.site}
			if _, err := New(cfg, nil, nil); err == nil {
				t.Fatalf("New accepted invalid website risk config: %+v", tc.site)
			}
		})
	}
}
