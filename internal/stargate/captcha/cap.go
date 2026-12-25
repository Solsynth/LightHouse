package captcha

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"src.solsynth.dev/sosys/stargate/config"
)

// capProvider verifies tokens issued by a self-hosted Cap (capd / trycap.dev)
// server. Each token is single-use and valid for two hours; capd's /siteverify
// accepts JSON {secret, response} (and action when the site key binds one).
type capProvider struct {
	siteKey   string
	endpoint  string
	secret    string
	scriptURL string
	verifyURL string
	client    *http.Client
}

func newCapProvider(cfg config.CaptchaPowConfig, client *http.Client) *capProvider {
	endpoint := cfg.URL()
	secret := strings.TrimSpace(cfg.Secret)
	if endpoint == "" || secret == "" {
		return nil
	}
	scriptURL := strings.TrimSpace(cfg.ScriptURL)
	if scriptURL == "" {
		scriptURL = DefaultCapScriptURL
	}
	return &capProvider{
		siteKey:   strings.TrimSpace(cfg.SiteKey),
		endpoint:  endpoint,
		secret:    secret,
		scriptURL: scriptURL,
		verifyURL: strings.TrimRight(endpoint, "/") + "/siteverify",
		client:    client,
	}
}

func (p *capProvider) ID() string { return ProviderCap }

func (p *capProvider) Kind() Kind { return KindPow }

func (p *capProvider) ClientConfig() ClientConfig {
	return ClientConfig{
		Provider:  ProviderCap,
		Kind:      KindPow,
		APIKey:    p.siteKey,
		Endpoint:  p.endpoint,
		ScriptURL: p.scriptURL,
	}
}

func (p *capProvider) Verify(ctx context.Context, token string, opts VerifyOptions) (bool, error) {
	payload := struct {
		Secret   string `json:"secret"`
		Response string `json:"response"`
		Action   string `json:"action,omitempty"`
	}{
		Secret:   p.secret,
		Response: token,
		Action:   strings.TrimSpace(opts.ProviderAction),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.verifyURL, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var result struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return false, fmt.Errorf("cap captcha verification: %w", err)
	}
	if result.Success {
		return true, nil
	}
	// A bad deployment credential is an error, not merely an invalid token, so
	// it surfaces in logs instead of looking like a visitor failing a challenge.
	switch {
	case strings.Contains(result.Error, "Invalid site key or secret"),
		strings.Contains(result.Error, "secret was made by an older Cap release"):
		return false, fmt.Errorf("cap captcha verification: %s", result.Error)
	default:
		return false, nil
	}
}
