package risk

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	jwksCacheTTL   = 10 * time.Minute
	jwksRefreshMin = 30 * time.Second
	maxJWKSBytes   = 1 << 20
)

type jwksDocument struct {
	Keys []jwk `json:"keys"`
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type cachedKey struct {
	kid string
	key *rsa.PublicKey
}

// Verifier validates the unified captcha proof JWT issued by Stargate, using
// the gateway's JWKS endpoint. It caches keys and only refreshes after a short
// cooldown so invalid tokens cannot hammer the key endpoint.
type Verifier struct {
	jwksURL  string
	issuer   string
	audience string
	client   *http.Client
	now      func() time.Time

	mu        sync.Mutex
	keys      []cachedKey
	fetchedAt time.Time
}

// NewVerifier builds a JWKS-backed unified captcha token verifier.
func NewVerifier(jwksURL, issuer, audience string, client *http.Client, now func() time.Time) *Verifier {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Verifier{
		jwksURL:  jwksURL,
		issuer:   issuer,
		audience: audience,
		client:   client,
		now:      now,
	}
}

// Verify checks the signature, expiry, token use, and configured issuer /
// audience, returning the captcha claims on success.
func (v *Verifier) Verify(ctx context.Context, tokenText string) (CaptchaClaims, error) {
	if strings.TrimSpace(tokenText) == "" {
		return CaptchaClaims{}, errors.New("empty captcha token")
	}
	keys, err := v.loadKeys(ctx, false)
	if err != nil && len(keys) == 0 {
		return CaptchaClaims{}, fmt.Errorf("load captcha JWKS: %w", err)
	}
	claims, err := v.tryKeys(tokenText, keys)
	if err == nil {
		return claims, nil
	}
	// The key may have rotated. Refresh at most once per cooldown.
	if fresh, refreshErr := v.loadKeys(ctx, true); refreshErr == nil && len(fresh) > 0 {
		if retryClaims, retryErr := v.tryKeys(tokenText, fresh); retryErr == nil {
			return retryClaims, nil
		}
	}
	if err != nil {
		return CaptchaClaims{}, err
	}
	return CaptchaClaims{}, errors.New("captcha token did not verify against any JWKS key")
}

func (v *Verifier) tryKeys(tokenText string, keys []cachedKey) (CaptchaClaims, error) {
	if len(keys) == 0 {
		return CaptchaClaims{}, errors.New("no JWKS keys available")
	}
	var lastErr error
	for _, k := range keys {
		parser := jwt.NewParser(
			jwt.WithValidMethods([]string{"RS256"}),
			jwt.WithExpirationRequired(),
			jwt.WithLeeway(30*time.Second),
			jwt.WithTimeFunc(v.now),
		)
		token, err := parser.ParseWithClaims(tokenText, jwt.MapClaims{}, func(t *jwt.Token) (any, error) {
			return k.key, nil
		})
		if err != nil || !token.Valid {
			if err != nil {
				lastErr = err
			}
			continue
		}
		raw, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			return CaptchaClaims{}, errors.New("captcha token claims are not a map")
		}
		return v.validateClaims(raw)
	}
	if lastErr == nil {
		lastErr = errors.New("captcha token signature is invalid")
	}
	return CaptchaClaims{}, lastErr
}

func (v *Verifier) validateClaims(claims jwt.MapClaims) (CaptchaClaims, error) {
	tokenUse, _ := claims["type"].(string)
	if tokenUse == "" {
		tokenUse, _ = claims["token_use"].(string)
	}
	if tokenUse != "captcha" {
		return CaptchaClaims{}, fmt.Errorf("unexpected token use %q", tokenUse)
	}
	if v.issuer != "" {
		iss, _ := claims["iss"].(string)
		if iss != v.issuer {
			return CaptchaClaims{}, fmt.Errorf("unexpected issuer %q", iss)
		}
	}
	if v.audience != "" && !mapClaimHasAudience(claims["aud"], v.audience) {
		return CaptchaClaims{}, errors.New("unexpected audience")
	}
	jti, _ := claims["jti"].(string)
	provider, _ := claims["provider"].(string)
	kind, _ := claims["kind"].(string)
	if jti == "" || provider == "" || (kind != "pow" && kind != "puzzle") {
		return CaptchaClaims{}, errors.New("captcha token is missing required claims")
	}
	exp, err := claims.GetExpirationTime()
	if err != nil || exp == nil {
		return CaptchaClaims{}, errors.New("captcha token is missing expiry")
	}
	if !exp.After(v.now()) {
		return CaptchaClaims{}, errors.New("captcha token has expired")
	}
	out := CaptchaClaims{
		ID:        jti,
		Provider:  provider,
		Kind:      kind,
		ExpiresAt: exp.Time,
	}
	if value, ok := claims["action"].(string); ok {
		out.Action = value
	}
	if value, ok := claims["ip"].(string); ok {
		out.IP = value
	}
	if value, ok := claims["sub"].(string); ok {
		out.Subject = value
	}
	return out, nil
}

func mapClaimHasAudience(value any, want string) bool {
	switch aud := value.(type) {
	case string:
		return aud == want
	case []any:
		for _, item := range aud {
			if s, ok := item.(string); ok && s == want {
				return true
			}
		}
	case []string:
		for _, s := range aud {
			if s == want {
				return true
			}
		}
	}
	return false
}

func (v *Verifier) loadKeys(ctx context.Context, force bool) ([]cachedKey, error) {
	now := v.now()
	v.mu.Lock()
	if len(v.keys) > 0 {
		age := now.Sub(v.fetchedAt)
		if !force && age < jwksCacheTTL {
			keys := append([]cachedKey(nil), v.keys...)
			v.mu.Unlock()
			return keys, nil
		}
		if force && age < jwksRefreshMin {
			keys := append([]cachedKey(nil), v.keys...)
			v.mu.Unlock()
			return keys, nil
		}
	}
	v.mu.Unlock()

	keys, err := v.fetchKeys(ctx)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	v.keys = keys
	v.fetchedAt = v.now()
	v.mu.Unlock()
	return append([]cachedKey(nil), keys...), nil
}

func (v *Verifier) fetchKeys(ctx context.Context) ([]cachedKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JWKS endpoint returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBytes))
	if err != nil {
		return nil, err
	}
	var doc jwksDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	keys := make([]cachedKey, 0, len(doc.Keys))
	for _, item := range doc.Keys {
		if item.Kty != "RSA" {
			continue
		}
		if item.Alg != "" && item.Alg != "RS256" {
			continue
		}
		if item.Use != "" && item.Use != "sig" {
			continue
		}
		pub, err := parseJWK(item)
		if err != nil {
			continue
		}
		keys = append(keys, cachedKey{kid: item.Kid, key: pub})
	}
	if len(keys) == 0 {
		return nil, errors.New("JWKS document contained no usable RSA signing key")
	}
	return keys, nil
}

func parseJWK(item jwk) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(item.N)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("invalid JWK modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(item.E)
	if err != nil || len(eBytes) == 0 || len(eBytes) > 4 {
		return nil, errors.New("invalid JWK exponent")
	}
	e := 0
	for _, b := range eBytes {
		e = e<<8 | int(b)
	}
	if e < 3 {
		return nil, errors.New("invalid JWK exponent")
	}
	n := new(big.Int).SetBytes(nBytes)
	if n.Sign() <= 0 || n.BitLen() < 1024 {
		return nil, errors.New("invalid JWK modulus size")
	}
	return &rsa.PublicKey{N: n, E: e}, nil
}
