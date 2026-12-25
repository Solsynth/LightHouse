// Package captcha implements Stargate's captcha gateway: one contract over
// proof-of-work (Cap / trycap.dev) and puzzle (Cloudflare Turnstile, hCaptcha,
// Google reCAPTCHA) providers, with policy-driven selection and verification.
package captcha

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/stargate/config"
)

// Kind is the coarse provider family. The gateway prefers proof of work by
// default; puzzle providers are the low-end-device escape hatch.
type Kind string

const (
	KindPow    Kind = "pow"
	KindPuzzle Kind = "puzzle"
)

// Canonical provider identifiers. Existing clients expect the puzzle names
// "cloudflare", "hcaptcha" and "recaptcha"; configuration also accepts the
// turnstile/google aliases.
const (
	ProviderCap       = "cap"
	ProviderTurnstile = "cloudflare"
	ProviderHCaptcha  = "hcaptcha"
	ProviderRecaptcha = "recaptcha"
)

// DefaultCapScriptURL is the cap-widget build used when the deployment does
// not configure a self-hosted widget script.
const DefaultCapScriptURL = "https://cdn.jsdelivr.net/npm/cap-widget@0.1.69"

// ClientConfig is the browser-facing description of one provider. It preserves
// the legacy {provider, apiKey} fields for existing clients and carries the
// Cap endpoint/script for proof-of-work.
type ClientConfig struct {
	Provider  string `json:"provider"`
	Kind      Kind   `json:"kind"`
	APIKey    string `json:"apiKey"`
	Endpoint  string `json:"endpoint,omitempty"`
	ScriptURL string `json:"scriptUrl,omitempty"`
}

// Config is the response of the captcha configuration endpoint. The top-level
// fields describe the selected provider; Available lists every provider the
// deployment can issue challenges through so a client on a low-end device can
// switch to a puzzle provider without another config request.
type Config struct {
	Provider  string         `json:"provider"`
	Kind      Kind           `json:"kind"`
	APIKey    string         `json:"apiKey"`
	Endpoint  string         `json:"endpoint,omitempty"`
	ScriptURL string         `json:"scriptUrl,omitempty"`
	Prefer    Kind           `json:"prefer"`
	Available []ClientConfig `json:"available"`
}

// Selection expresses what the client asks the gateway to choose. Prefer and
// Provider are optional; LowEnd is the explicit opt-in for puzzle providers on
// devices where proof of work would be a poor experience.
type Selection struct {
	Prefer   Kind
	Provider string
	LowEnd   bool
}

// Provider is one captcha backend.
type Provider interface {
	ID() string
	Kind() Kind
	ClientConfig() ClientConfig
	Verify(ctx context.Context, token string, opts VerifyOptions) (bool, error)
}

// Gateway is the configured set of captcha providers plus selection and
// verification policy. It is safe for concurrent use.
type Gateway struct {
	pow       Provider
	puzzles   []Provider
	prefer    Kind
	enabled   bool
	required  bool
	nilConfig bool
	codec     TokenCodec
	tokenTTL  time.Duration
}

// New builds the gateway from configuration. A nil client uses a 10s timeout
// client shared with the rest of the auth service. An optional TokenCodec
// mints and verifies unified proof tokens; without one the gateway still
// verifies provider tokens but Exchange returns no unified token.
func New(cfg *config.Config, client *http.Client, codecs ...TokenCodec) *Gateway {
	if cfg == nil {
		return &Gateway{nilConfig: true}
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	g := &Gateway{
		prefer:   parseKind(cfg.Captcha.PreferredKind()),
		tokenTTL: cfg.CaptchaTokenLifetime(),
	}
	if len(codecs) > 0 {
		g.codec = codecs[0]
	}
	if cfg.Captcha.Skip {
		g.required = !cfg.Captcha.AllowDisabled
		return g
	}
	if powCfg := cfg.Captcha.Pow; powCfg.Configured() {
		g.pow = newCapProvider(powCfg, client)
	}
	seen := map[string]bool{}
	defaultPuzzle := normalizeProvider(cfg.Captcha.Provider)
	for _, puzzleCfg := range cfg.Captcha.PuzzleProviders() {
		p := newPuzzleProvider(puzzleCfg, client)
		if p == nil || seen[p.ID()] {
			continue
		}
		seen[p.ID()] = true
		g.puzzles = append(g.puzzles, p)
	}
	// Provider names the default puzzle provider when several are configured.
	if defaultPuzzle != "" {
		for i, p := range g.puzzles {
			if p.ID() == defaultPuzzle {
				if i > 0 {
					g.puzzles = append([]Provider{p}, append(g.puzzles[:i], g.puzzles[i+1:]...)...)
				}
				break
			}
		}
	}
	g.enabled = g.pow != nil || len(g.puzzles) > 0
	g.required = !g.enabled && !cfg.Captcha.AllowDisabled
	return g
}

// Enabled reports whether at least one provider can issue and verify tokens.
func (g *Gateway) Enabled() bool {
	return g != nil && g.enabled
}

// Required reports that captcha-gated flows are misconfigured: no provider is
// usable and the deployment did not explicitly opt out.
func (g *Gateway) Required() bool {
	if g == nil || g.nilConfig {
		return true
	}
	return g.required
}

// Prefer returns the configured default kind.
func (g *Gateway) Prefer() Kind {
	if g == nil || g.prefer == "" {
		return KindPow
	}
	return g.prefer
}

// Available returns every configured provider, proof of work first. The
// returned slice is fresh; callers cannot mutate gateway state.
func (g *Gateway) Available() []ClientConfig {
	if g == nil {
		return []ClientConfig{}
	}
	out := make([]ClientConfig, 0, len(g.puzzles)+1)
	if g.pow != nil {
		out = append(out, g.pow.ClientConfig())
	}
	for _, p := range g.puzzles {
		out = append(out, p.ClientConfig())
	}
	return out
}

// Select chooses the provider that best fits the case. Explicit Provider wins
// over kind preference; LowEnd asks for a puzzle provider; otherwise the
// configured default (proof of work) applies, falling back to the other kind
// when the preferred one is unavailable.
func (g *Gateway) Select(sel Selection) (ClientConfig, bool) {
	if g == nil || !g.enabled {
		return ClientConfig{}, false
	}
	if explicit := normalizeProvider(sel.Provider); explicit != "" {
		if p := g.provider(explicit); p != nil {
			return p.ClientConfig(), true
		}
		return ClientConfig{}, false
	}
	prefer := parseKind(string(sel.Prefer))
	if prefer == "" {
		if sel.LowEnd {
			prefer = KindPuzzle
		} else {
			prefer = g.Prefer()
		}
	}
	if prefer == KindPuzzle {
		if len(g.puzzles) > 0 {
			return g.puzzles[0].ClientConfig(), true
		}
		if g.pow != nil {
			return g.pow.ClientConfig(), true
		}
		return ClientConfig{}, false
	}
	if g.pow != nil {
		return g.pow.ClientConfig(), true
	}
	if len(g.puzzles) > 0 {
		return g.puzzles[0].ClientConfig(), true
	}
	return ClientConfig{}, false
}

// Config builds the client-facing configuration response for a selection.
func (g *Gateway) Config(sel Selection) Config {
	out := Config{
		Prefer:    g.Prefer(),
		Available: g.Available(),
	}
	if chosen, ok := g.Select(sel); ok {
		out.Provider = chosen.Provider
		out.Kind = chosen.Kind
		out.APIKey = chosen.APIKey
		out.Endpoint = chosen.Endpoint
		out.ScriptURL = chosen.ScriptURL
	}
	return out
}

// Verify checks a captcha token. A valid unified proof token is accepted
// directly; otherwise the provider token is verified with the hinted provider
// (or providers are tried in preferred order).
//
// Fail-closed: an unconfigured verifier is a misconfiguration, not a pass. It
// is only tolerated when the deployment opted out with [captcha]
// allow_disabled = true.
func (g *Gateway) Verify(ctx context.Context, token string, opts VerifyOptions) (bool, error) {
	if g == nil || g.nilConfig {
		return false, errors.New("the server misconfigured for the captcha")
	}
	if g.required {
		return false, errors.New("the server misconfigured for the captcha: captcha is not configured")
	}
	if !g.enabled {
		return true, nil // explicitly opted out with [captcha] allow_disabled
	}
	if strings.TrimSpace(token) == "" {
		return false, nil
	}
	if claims, ok := g.verifyUnified(token); ok {
		if !actionMatches(claims.Action, opts.Action) {
			return false, nil
		}
		return true, nil
	}
	_, ok, err := g.verifyProviderToken(ctx, token, opts)
	return ok, err
}

// Exchange verifies a captcha token and returns a unified proof token for it.
// An already-valid unified token is returned unchanged. The bool reports
// whether the input was accepted; a nil token with accepted=true means the
// deployment opted out of captcha or no codec is wired.
//
// The unified token's action is opts.Action; callers that know the flow
// (signup, recovery, API) should pass it so Blade can scope the proof.
func (g *Gateway) Exchange(ctx context.Context, token string, opts VerifyOptions) (IssuedToken, bool, error) {
	if g == nil || g.nilConfig {
		return IssuedToken{}, false, errors.New("the server misconfigured for the captcha")
	}
	if g.required {
		return IssuedToken{}, false, errors.New("the server misconfigured for the captcha: captcha is not configured")
	}
	if !g.enabled {
		return IssuedToken{}, true, nil // explicitly opted out
	}
	if strings.TrimSpace(token) == "" {
		return IssuedToken{}, false, nil
	}
	if claims, ok := g.verifyUnified(token); ok {
		if !actionMatches(claims.Action, opts.Action) {
			return IssuedToken{}, false, nil
		}
		return IssuedToken{Token: token, Claims: claims}, true, nil
	}
	provider, ok, err := g.verifyProviderToken(ctx, token, opts)
	if err != nil || !ok {
		return IssuedToken{}, ok, err
	}
	now := time.Now().UTC()
	claims := UnifiedClaims{
		ID:        uuid.NewString(),
		Subject:   strings.TrimSpace(opts.Subject),
		Provider:  provider.ID(),
		Kind:      provider.Kind(),
		Action:    strings.TrimSpace(opts.Action),
		IP:        strings.TrimSpace(opts.RemoteIP),
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(g.tokenTTLOrDefault()).Unix(),
	}
	if g.codec == nil {
		return IssuedToken{Claims: claims}, true, nil
	}
	signed, err := g.codec.IssueCaptchaToken(claims)
	if err != nil {
		return IssuedToken{}, false, err
	}
	return IssuedToken{Token: signed, Claims: claims}, true, nil
}

// verifyProviderToken checks a provider-issued token and returns the provider
// that accepted it. With opts.Provider set only that provider is consulted.
func (g *Gateway) verifyProviderToken(ctx context.Context, token string, opts VerifyOptions) (Provider, bool, error) {
	if strings.TrimSpace(opts.Provider) != "" {
		p := g.provider(normalizeProvider(opts.Provider))
		if p == nil {
			return nil, false, fmt.Errorf("captcha provider %q is not configured", opts.Provider)
		}
		ok, err := p.Verify(ctx, token, opts)
		return p, ok, err
	}
	var firstErr error
	for _, p := range g.verificationOrder() {
		ok, err := p.Verify(ctx, token, opts)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if ok {
			return p, true, nil
		}
	}
	if firstErr != nil {
		return nil, false, firstErr
	}
	return nil, false, nil
}

// verifyUnified accepts a signed unified proof token and enforces its expiry
// and shape. Action scoping is checked by the caller against its expected
// action.
func (g *Gateway) verifyUnified(token string) (UnifiedClaims, bool) {
	if g == nil || g.codec == nil || strings.Count(token, ".") != 2 {
		return UnifiedClaims{}, false
	}
	claims, ok := g.codec.VerifyCaptchaToken(token)
	if !ok {
		return UnifiedClaims{}, false
	}
	if claims.Provider == "" || claims.Kind == "" || claims.ExpiresAt == 0 {
		return UnifiedClaims{}, false
	}
	if time.Now().Unix() >= claims.ExpiresAt {
		return UnifiedClaims{}, false
	}
	return claims, true
}

func (g *Gateway) tokenTTLOrDefault() time.Duration {
	if g.tokenTTL > 0 {
		return g.tokenTTL
	}
	return DefaultTokenTTL
}

// TokenTTL returns the lifetime applied to newly minted unified proof tokens.
func (g *Gateway) TokenTTL() time.Duration {
	if g == nil {
		return DefaultTokenTTL
	}
	return g.tokenTTLOrDefault()
}

// actionMatches allows a generic proof (empty action) through and rejects a
// proof minted for a different named action.
func actionMatches(claimed, expected string) bool {
	claimed = strings.TrimSpace(claimed)
	expected = strings.TrimSpace(expected)
	if expected == "" || claimed == "" {
		return true
	}
	return claimed == expected
}

func (g *Gateway) verificationOrder() []Provider {
	order := make([]Provider, 0, len(g.puzzles)+1)
	if g.Prefer() == KindPow {
		if g.pow != nil {
			order = append(order, g.pow)
		}
		order = append(order, g.puzzles...)
		return order
	}
	order = append(order, g.puzzles...)
	if g.pow != nil {
		order = append(order, g.pow)
	}
	return order
}

func (g *Gateway) provider(id string) Provider {
	if id == "" {
		return nil
	}
	if g.pow != nil && g.pow.ID() == id {
		return g.pow
	}
	for _, p := range g.puzzles {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

func parseKind(value string) Kind {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case string(KindPow):
		return KindPow
	case string(KindPuzzle):
		return KindPuzzle
	default:
		return ""
	}
}

// normalizeProvider maps configuration/client aliases to canonical IDs.
func normalizeProvider(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "cap", "capd", "trycap", "pow":
		return ProviderCap
	case "cloudflare", "turnstile", "cf-turnstile":
		return ProviderTurnstile
	case "hcaptcha", "h-captcha":
		return ProviderHCaptcha
	case "google", "recaptcha", "google-recaptcha", "grecaptcha":
		return ProviderRecaptcha
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}
