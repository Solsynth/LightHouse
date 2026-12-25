package captcha

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"src.solsynth.dev/sosys/stargate/config"
)

func baseTestConfig() *config.Config {
	cfg := config.Default()
	cfg.Captcha.Provider = ""
	cfg.Captcha.APIKey = ""
	cfg.Captcha.APISecret = ""
	cfg.Captcha.Pow = config.CaptchaPowConfig{}
	cfg.Captcha.Puzzle = nil
	return cfg
}

// TestCaptchaVerifyFormEncodesToken pins the form encoding: the token is
// attacker-controlled, and raw concatenation let `x&secret=ATTACKER` inject a
// second `secret` parameter into the provider request.
func TestCaptchaVerifyFormEncodesToken(t *testing.T) {
	const secret = "s3cret"
	const token = "x&secret=ATTACKER"
	values, err := url.ParseQuery(captchaVerifyForm(secret, token))
	if err != nil {
		t.Fatalf("parse form: %v", err)
	}
	if got := values["secret"]; len(got) != 1 || got[0] != secret {
		t.Fatalf("secret = %v, want exactly [%q]", got, secret)
	}
	if got := values.Get("response"); got != token {
		t.Fatalf("response = %q, want %q", got, token)
	}
}

func TestPuzzleProviderVerifiesAndEncodes(t *testing.T) {
	var mu sync.Mutex
	var last url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		mu.Lock()
		last = r.PostForm
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"success": r.PostForm.Get("response") == "good"})
	}))
	defer srv.Close()

	original := puzzleVerifyURLs[ProviderHCaptcha]
	puzzleVerifyURLs[ProviderHCaptcha] = srv.URL
	defer func() { puzzleVerifyURLs[ProviderHCaptcha] = original }()

	p := newPuzzleProvider(config.CaptchaPuzzleConfig{
		Provider: "hcaptcha",
		SiteKey:  "site-key",
		Secret:   "s3cret",
	}, srv.Client())
	if p == nil {
		t.Fatal("newPuzzleProvider returned nil")
	}
	if got := p.ClientConfig(); got.Provider != ProviderHCaptcha || got.Kind != KindPuzzle || got.APIKey != "site-key" {
		t.Fatalf("client config = %+v", got)
	}

	ok, err := p.Verify(context.Background(), "good", VerifyOptions{RemoteIP: "203.0.113.7"})
	if err != nil || !ok {
		t.Fatalf("Verify(good) = %v, %v; want true, nil", ok, err)
	}
	mu.Lock()
	got := last
	mu.Unlock()
	if got.Get("secret") != "s3cret" || got.Get("response") != "good" || got.Get("remoteip") != "203.0.113.7" {
		t.Fatalf("form = %v", got)
	}

	ok, err = p.Verify(context.Background(), "x&secret=ATTACKER", VerifyOptions{})
	if err != nil || ok {
		t.Fatalf("Verify(injected) = %v, %v; want false, nil", ok, err)
	}
	mu.Lock()
	got = last
	mu.Unlock()
	if secrets := got["secret"]; len(secrets) != 1 || secrets[0] != "s3cret" {
		t.Fatalf("secret params = %v, want exactly [s3cret]", secrets)
	}
	if got.Get("response") != "x&secret=ATTACKER" {
		t.Fatalf("response = %q", got.Get("response"))
	}
}

func TestCapProviderVerifiesJSON(t *testing.T) {
	var mu sync.Mutex
	var last map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/site-key/siteverify" {
			t.Errorf("path = %q, want /site-key/siteverify", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		mu.Lock()
		last = body
		mu.Unlock()
		if body["secret"] == "bad-secret" {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Invalid site key or secret"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": body["response"] == "good-token"})
	}))
	defer srv.Close()

	p := newCapProvider(config.CaptchaPowConfig{
		Endpoint: srv.URL + "/site-key/",
		Secret:   "sk-test",
	}, srv.Client())
	if p == nil {
		t.Fatal("newCapProvider returned nil")
	}
	if got := p.ClientConfig(); got.Provider != ProviderCap || got.Kind != KindPow || got.Endpoint != srv.URL+"/site-key/" || got.ScriptURL != DefaultCapScriptURL {
		t.Fatalf("client config = %+v", got)
	}

	ok, err := p.Verify(context.Background(), "good-token", VerifyOptions{ProviderAction: "signup"})
	if err != nil || !ok {
		t.Fatalf("Verify(good) = %v, %v; want true, nil", ok, err)
	}
	mu.Lock()
	got := last
	mu.Unlock()
	if got["secret"] != "sk-test" || got["response"] != "good-token" || got["action"] != "signup" {
		t.Fatalf("verify payload = %v", got)
	}

	ok, err = p.Verify(context.Background(), "bad-token", VerifyOptions{})
	if err != nil || ok {
		t.Fatalf("Verify(bad token) = %v, %v; want false, nil", ok, err)
	}

	bad := newCapProvider(config.CaptchaPowConfig{Endpoint: srv.URL + "/site-key/", Secret: "bad-secret"}, srv.Client())
	ok, err = bad.Verify(context.Background(), "good-token", VerifyOptions{})
	if ok || err == nil || !strings.Contains(err.Error(), "Invalid site key or secret") {
		t.Fatalf("Verify(bad secret) = %v, %v; want false with config error", ok, err)
	}
}

func TestGatewaySelectionPrefersPowAndHonorsLowEnd(t *testing.T) {
	cfg := baseTestConfig()
	cfg.Captcha.Pow = config.CaptchaPowConfig{Endpoint: "https://cap.example.com/site/", Secret: "sk-test"}
	cfg.Captcha.Puzzle = []config.CaptchaPuzzleConfig{
		{Provider: "turnstile", SiteKey: "turn-key", Secret: "turn-secret"},
		{Provider: "google", SiteKey: "google-key", Secret: "google-secret"},
	}
	g := New(cfg, nil)
	if !g.Enabled() || g.Required() {
		t.Fatalf("Enabled=%v Required=%v", g.Enabled(), g.Required())
	}

	got := g.Config(Selection{})
	if got.Provider != ProviderCap || got.Kind != KindPow || got.Endpoint != "https://cap.example.com/site/" || got.ScriptURL != DefaultCapScriptURL {
		t.Fatalf("default config = %+v", got)
	}
	if got.Prefer != KindPow {
		t.Fatalf("Prefer = %q, want pow", got.Prefer)
	}
	if len(got.Available) != 3 || got.Available[0].Provider != ProviderCap || got.Available[1].Provider != ProviderTurnstile || got.Available[2].Provider != ProviderRecaptcha {
		t.Fatalf("Available = %+v", got.Available)
	}

	got = g.Config(Selection{LowEnd: true})
	if got.Provider != ProviderTurnstile || got.Kind != KindPuzzle || got.APIKey != "turn-key" {
		t.Fatalf("low-end config = %+v, want turnstile puzzle", got)
	}

	got = g.Config(Selection{Prefer: KindPuzzle})
	if got.Provider != ProviderTurnstile || got.Kind != KindPuzzle {
		t.Fatalf("prefer puzzle config = %+v", got)
	}

	got = g.Config(Selection{Provider: "google"})
	if got.Provider != ProviderRecaptcha || got.Kind != KindPuzzle || got.APIKey != "google-key" {
		t.Fatalf("explicit provider config = %+v", got)
	}

	got = g.Config(Selection{Provider: "missing"})
	if got.Provider != "" || got.Kind != "" {
		t.Fatalf("unknown provider config = %+v", got)
	}
}

func TestGatewayPuzzleDefaultAndFallbacks(t *testing.T) {
	cfg := baseTestConfig()
	cfg.Captcha.Provider = "hcaptcha"
	cfg.Captcha.Puzzle = []config.CaptchaPuzzleConfig{
		{Provider: "cloudflare", SiteKey: "turn-key", Secret: "turn-secret"},
		{Provider: "hcaptcha", SiteKey: "h-key", Secret: "h-secret"},
	}
	g := New(cfg, nil)
	// Provider names the default puzzle provider even when it is not first.
	got := g.Config(Selection{LowEnd: true})
	if got.Provider != ProviderHCaptcha || got.APIKey != "h-key" {
		t.Fatalf("low-end config = %+v, want hcaptcha", got)
	}
	// No PoW provider: the default policy falls back to puzzle.
	got = g.Config(Selection{})
	if got.Provider != ProviderHCaptcha || got.Kind != KindPuzzle {
		t.Fatalf("fallback config = %+v", got)
	}

	powOnly := baseTestConfig()
	powOnly.Captcha.Pow = config.CaptchaPowConfig{Endpoint: "https://cap.example.com/site/", Secret: "sk-test"}
	g = New(powOnly, nil)
	got = g.Config(Selection{LowEnd: true})
	if got.Provider != ProviderCap || got.Kind != KindPow {
		t.Fatalf("pow fallback config = %+v", got)
	}

	preferPuzzle := baseTestConfig()
	preferPuzzle.Captcha.Prefer = "puzzle"
	preferPuzzle.Captcha.Pow = config.CaptchaPowConfig{Endpoint: "https://cap.example.com/site/", Secret: "sk-test"}
	preferPuzzle.Captcha.Puzzle = []config.CaptchaPuzzleConfig{{Provider: "cloudflare", SiteKey: "turn-key", Secret: "turn-secret"}}
	g = New(preferPuzzle, nil)
	got = g.Config(Selection{})
	if got.Provider != ProviderTurnstile || got.Kind != KindPuzzle || got.Prefer != KindPuzzle {
		t.Fatalf("prefer puzzle config = %+v", got)
	}
}

func TestGatewayVerifyTriesConfiguredProviders(t *testing.T) {
	var capCalls, puzzleCalls atomic.Int32
	capSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capCalls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": body["response"] == "cap-token"})
	}))
	defer capSrv.Close()
	puzzleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		puzzleCalls.Add(1)
		_ = r.ParseForm()
		_ = json.NewEncoder(w).Encode(map[string]any{"success": r.PostForm.Get("response") == "puzzle-token"})
	}))
	defer puzzleSrv.Close()

	original := puzzleVerifyURLs[ProviderHCaptcha]
	puzzleVerifyURLs[ProviderHCaptcha] = puzzleSrv.URL
	defer func() { puzzleVerifyURLs[ProviderHCaptcha] = original }()

	cfg := baseTestConfig()
	cfg.Captcha.Pow = config.CaptchaPowConfig{Endpoint: capSrv.URL + "/site/", Secret: "sk-test"}
	cfg.Captcha.Puzzle = []config.CaptchaPuzzleConfig{{Provider: "hcaptcha", SiteKey: "h-key", Secret: "h-secret"}}
	g := New(cfg, nil)

	if ok, err := g.Verify(context.Background(), "cap-token", VerifyOptions{}); err != nil || !ok {
		t.Fatalf("Verify(cap-token) = %v, %v", ok, err)
	}
	if ok, err := g.Verify(context.Background(), "puzzle-token", VerifyOptions{}); err != nil || !ok {
		t.Fatalf("Verify(puzzle-token) = %v, %v", ok, err)
	}

	capBefore := capCalls.Load()
	if ok, err := g.Verify(context.Background(), "puzzle-token", VerifyOptions{Provider: "hcaptcha"}); err != nil || !ok {
		t.Fatalf("Verify(puzzle-token, hint) = %v, %v", ok, err)
	}
	if capCalls.Load() != capBefore {
		t.Fatal("provider hint still called the proof-of-work provider")
	}

	if ok, err := g.Verify(context.Background(), "wrong-token", VerifyOptions{}); err != nil || ok {
		t.Fatalf("Verify(wrong-token) = %v, %v; want false, nil", ok, err)
	}
	if ok, err := g.Verify(context.Background(), "wrong-token", VerifyOptions{Provider: "missing"}); ok || err == nil {
		t.Fatalf("Verify(unknown provider) = %v, %v; want false with error", ok, err)
	}
	if ok, err := g.Verify(context.Background(), "   ", VerifyOptions{}); err != nil || ok {
		t.Fatalf("Verify(empty) = %v, %v; want false, nil", ok, err)
	}
}

type memoryCodec struct {
	mu     sync.Mutex
	next   int
	tokens map[string]UnifiedClaims
}

func newMemoryCodec() *memoryCodec {
	return &memoryCodec{tokens: map[string]UnifiedClaims{}}
}

func (c *memoryCodec) IssueCaptchaToken(claims UnifiedClaims) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	token := fmt.Sprintf("unified.%d.proof", c.next)
	c.tokens[token] = claims
	return token, nil
}

func (c *memoryCodec) VerifyCaptchaToken(token string) (UnifiedClaims, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	claims, ok := c.tokens[token]
	return claims, ok
}

func TestGatewayExchangeIssuesAndAcceptsUnifiedToken(t *testing.T) {
	puzzleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		_ = json.NewEncoder(w).Encode(map[string]any{"success": r.PostForm.Get("response") == "puzzle-token"})
	}))
	defer puzzleSrv.Close()
	original := puzzleVerifyURLs[ProviderHCaptcha]
	puzzleVerifyURLs[ProviderHCaptcha] = puzzleSrv.URL
	defer func() { puzzleVerifyURLs[ProviderHCaptcha] = original }()

	cfg := baseTestConfig()
	cfg.Captcha.TokenLifetime = "2m"
	cfg.Captcha.Puzzle = []config.CaptchaPuzzleConfig{{Provider: "hcaptcha", SiteKey: "h-key", Secret: "h-secret"}}
	codec := newMemoryCodec()
	g := New(cfg, nil, codec)
	if got := g.TokenTTL(); got != 2*time.Minute {
		t.Fatalf("TokenTTL = %v, want 2m", got)
	}

	before := time.Now().UTC().Unix()
	issued, valid, err := g.Exchange(context.Background(), "puzzle-token", VerifyOptions{
		Provider: "hcaptcha",
		Action:   ActionSignup,
		RemoteIP: "203.0.113.7",
	})
	if err != nil || !valid || issued.Token == "" {
		t.Fatalf("Exchange = %+v, %v, %v", issued, valid, err)
	}
	if issued.Claims.Provider != ProviderHCaptcha || issued.Claims.Kind != KindPuzzle ||
		issued.Claims.Action != ActionSignup || issued.Claims.IP != "203.0.113.7" || issued.Claims.ID == "" {
		t.Fatalf("issued claims = %+v", issued.Claims)
	}
	if issued.Claims.IssuedAt < before || issued.Claims.ExpiresAt-issued.Claims.IssuedAt != 120 {
		t.Fatalf("issued times = iat %d exp %d", issued.Claims.IssuedAt, issued.Claims.ExpiresAt)
	}
	if got := issued.ExpiresIn(time.Unix(issued.Claims.IssuedAt, 0)); got != 120 {
		t.Fatalf("ExpiresIn = %d, want 120", got)
	}
	unifiedToken := issued.Token

	// The unified proof satisfies verification and respects its action scope.
	if ok, err := g.Verify(context.Background(), issued.Token, VerifyOptions{Action: ActionSignup}); err != nil || !ok {
		t.Fatalf("Verify(unified, signup) = %v, %v", ok, err)
	}
	if ok, err := g.Verify(context.Background(), issued.Token, VerifyOptions{}); err != nil || !ok {
		t.Fatalf("Verify(unified, generic) = %v, %v", ok, err)
	}
	if ok, err := g.Verify(context.Background(), issued.Token, VerifyOptions{Action: ActionRecover}); err != nil || ok {
		t.Fatalf("Verify(unified, recover) = %v, %v; want false, nil", ok, err)
	}

	// Exchanging an existing unified token returns it unchanged.
	again, valid, err := g.Exchange(context.Background(), issued.Token, VerifyOptions{Action: ActionSignup})
	if err != nil || !valid || again.Token != issued.Token {
		t.Fatalf("Exchange(unified) = %+v, %v, %v", again, valid, err)
	}
	if _, valid, err := g.Exchange(context.Background(), issued.Token, VerifyOptions{Action: ActionRecover}); err != nil || valid {
		t.Fatalf("Exchange(unified, wrong action) = %v, %v; want false, nil", valid, err)
	}

	// Invalid provider tokens are rejected without minting.
	if issued, valid, err := g.Exchange(context.Background(), "wrong-token", VerifyOptions{}); err != nil || valid || issued.Token != "" {
		t.Fatalf("Exchange(wrong) = %+v, %v, %v", issued, valid, err)
	}

	// Without a codec the gateway still accepts the provider token but mints
	// no unified token.
	noCodec := New(cfg, nil)
	noCodecIssued, valid, err := noCodec.Exchange(context.Background(), "puzzle-token", VerifyOptions{Provider: "hcaptcha", Action: ActionSignup})
	if err != nil || !valid || noCodecIssued.Token != "" || noCodecIssued.Claims.Provider != ProviderHCaptcha {
		t.Fatalf("Exchange(no codec) = %+v, %v, %v", noCodecIssued, valid, err)
	}

	// Expired unified tokens are rejected even when the codec returns them.
	if _, ok := g.verifyUnified(unifiedToken); !ok {
		t.Fatal("sanity: issued token should verify")
	}
	codec.mu.Lock()
	expired := codec.tokens[unifiedToken]
	expired.ExpiresAt = time.Now().Add(-time.Second).Unix()
	codec.tokens[unifiedToken] = expired
	codec.mu.Unlock()
	if ok, err := g.Verify(context.Background(), unifiedToken, VerifyOptions{Provider: "hcaptcha"}); err != nil || ok {
		t.Fatalf("Verify(expired unified) = %v, %v; want false, nil", ok, err)
	}
}

func TestGatewayPolicyFailsClosed(t *testing.T) {
	if _, err := New(nil, nil).Verify(context.Background(), "token", VerifyOptions{}); err == nil {
		t.Fatal("nil config must fail closed")
	}
	if _, err := New(baseTestConfig(), nil).Verify(context.Background(), "token", VerifyOptions{}); err == nil {
		t.Fatal("unconfigured gateway without opt-out must fail closed")
	}

	optedOut := baseTestConfig()
	optedOut.Captcha.AllowDisabled = true
	g := New(optedOut, nil)
	if g.Enabled() || g.Required() {
		t.Fatalf("opted-out gateway Enabled=%v Required=%v", g.Enabled(), g.Required())
	}
	if ok, err := g.Verify(context.Background(), "", VerifyOptions{}); err != nil || !ok {
		t.Fatalf("opted-out Verify = %v, %v; want true, nil", ok, err)
	}

	skipped := baseTestConfig()
	skipped.Captcha.Skip = true
	skipped.Captcha.Pow = config.CaptchaPowConfig{Endpoint: "https://cap.example.com/site/", Secret: "sk-test"}
	g = New(skipped, nil)
	if g.Enabled() || !g.Required() {
		t.Fatalf("skipped gateway Enabled=%v Required=%v", g.Enabled(), g.Required())
	}
}

func TestGatewayProviderUnavailableErrors(t *testing.T) {
	cfg := baseTestConfig()
	cfg.Captcha.Puzzle = []config.CaptchaPuzzleConfig{{Provider: "hcaptcha", SiteKey: "k", Secret: "s"}}
	// Point the provider at an unroutable closed endpoint to force a transport error.
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	original := puzzleVerifyURLs[ProviderHCaptcha]
	puzzleVerifyURLs[ProviderHCaptcha] = srv.URL
	defer func() { puzzleVerifyURLs[ProviderHCaptcha] = original }()

	g := New(cfg, nil)
	ok, err := g.Verify(context.Background(), "token", VerifyOptions{})
	if ok || err == nil {
		t.Fatalf("Verify with unavailable provider = %v, %v; want false with error", ok, err)
	}
}
