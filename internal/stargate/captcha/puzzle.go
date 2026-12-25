package captcha

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"src.solsynth.dev/sosys/stargate/config"
)

// puzzleVerifyURLs maps canonical puzzle IDs to their siteverify endpoints.
var puzzleVerifyURLs = map[string]string{
	ProviderTurnstile: "https://challenges.cloudflare.com/turnstile/v0/siteverify",
	ProviderHCaptcha:  "https://hcaptcha.com/siteverify",
	ProviderRecaptcha: "https://www.google.com/recaptcha/siteverify",
}

// puzzleProvider is a Turnstile, hCaptcha or reCAPTCHA verifier.
type puzzleProvider struct {
	id        string
	siteKey   string
	secret    string
	verifyURL string
	client    *http.Client
}

func newPuzzleProvider(cfg config.CaptchaPuzzleConfig, client *http.Client) *puzzleProvider {
	id := normalizeProvider(cfg.Provider)
	verifyURL, ok := puzzleVerifyURLs[id]
	if !ok {
		return nil
	}
	secret := cfg.PrivateKey()
	if secret == "" {
		return nil
	}
	return &puzzleProvider{
		id:        id,
		siteKey:   cfg.PublicKey(),
		secret:    secret,
		verifyURL: verifyURL,
		client:    client,
	}
}

func (p *puzzleProvider) ID() string { return p.id }

func (p *puzzleProvider) Kind() Kind { return KindPuzzle }

func (p *puzzleProvider) ClientConfig() ClientConfig {
	return ClientConfig{
		Provider: p.id,
		Kind:     KindPuzzle,
		APIKey:   p.siteKey,
	}
}

func (p *puzzleProvider) Verify(ctx context.Context, token string, opts VerifyOptions) (bool, error) {
	values, err := url.ParseQuery(captchaVerifyForm(p.secret, token))
	if err != nil {
		return false, err
	}
	if ip := strings.TrimSpace(opts.RemoteIP); ip != "" {
		values.Set("remoteip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.verifyURL, strings.NewReader(values.Encode()))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var result struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return false, fmt.Errorf("%s captcha verification: %w", p.id, err)
	}
	return result.Success, nil
}

// captchaVerifyForm encodes a puzzle provider's verification form. Kept as a
// helper because a token such as `x&secret=ATTACKER` must never inject a
// second secret parameter.
func captchaVerifyForm(secret, token string) string {
	return url.Values{"secret": {secret}, "response": {token}}.Encode()
}
