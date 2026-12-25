package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"src.solsynth.dev/sosys/stargate/captcha"
	"src.solsynth.dev/sosys/stargate/model"
)

func newCaptchaTokenTestService(t *testing.T) *JWTService {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return &JWTService{
		issuer:       "solar-network",
		validIssuers: []string{"solar-network"},
		audience:     "https://auth.example",
		private:      key,
		public:       &key.PublicKey,
	}
}

func TestIssueAndVerifyCaptchaToken(t *testing.T) {
	svc := newCaptchaTokenTestService(t)
	claims := captcha.UnifiedClaims{
		ID:       uuid.NewString(),
		Provider: captcha.ProviderCap,
		Kind:     captcha.KindPow,
		Action:   captcha.ActionSignup,
		IP:       "203.0.113.7",
	}
	tokenText, err := svc.IssueCaptchaToken(claims)
	if err != nil {
		t.Fatalf("IssueCaptchaToken: %v", err)
	}
	parsed, err := jwt.Parse(tokenText, func(token *jwt.Token) (any, error) {
		return &svc.private.PublicKey, nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("parse captcha token: valid=%v err=%v", parsed.Valid, err)
	}
	raw := parsed.Claims.(jwt.MapClaims)
	if raw["type"] != TokenUseCaptcha || raw["provider"] != captcha.ProviderCap || raw["kind"] != string(captcha.KindPow) ||
		raw["action"] != captcha.ActionSignup || raw["ip"] != "203.0.113.7" || raw["jti"] != claims.ID {
		t.Fatalf("captcha token claims = %v", raw)
	}
	if raw["iss"] != "solar-network" || raw["aud"] != "https://auth.example" {
		t.Fatalf("issuer/audience claims = %v", raw)
	}

	got, ok := svc.VerifyCaptchaToken(tokenText)
	if !ok {
		t.Fatal("VerifyCaptchaToken rejected a freshly issued token")
	}
	if got.ID != claims.ID || got.Provider != claims.Provider || got.Kind != claims.Kind ||
		got.Action != claims.Action || got.IP != claims.IP {
		t.Fatalf("verified claims = %+v", got)
	}
	if got.IssuedAt == 0 || got.ExpiresAt-got.IssuedAt != int64(captcha.DefaultTokenTTL.Seconds()) {
		t.Fatalf("lifetime = %d..%d, want default TTL", got.IssuedAt, got.ExpiresAt)
	}

	// The token must never authenticate as a bearer token, even though it is
	// signed with the same key and issuer as user tokens.
	auth := NewTokenAuthService(nil, nil, svc, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	authenticated, _, message, use := auth.AuthenticateToken(context.Background(), tokenText, "")
	if authenticated {
		t.Fatal("captcha token authenticated as a bearer token")
	}
	if use != TokenUseCaptcha || !strings.Contains(message, "Captcha token") {
		t.Fatalf("AuthenticateToken = use %q message %q", use, message)
	}
}

func TestVerifyCaptchaTokenRejectsExpiredAndWrongType(t *testing.T) {
	svc := newCaptchaTokenTestService(t)
	now := time.Now().UTC()
	expired, err := svc.IssueCaptchaToken(captcha.UnifiedClaims{
		ID:        uuid.NewString(),
		Provider:  captcha.ProviderHCaptcha,
		Kind:      captcha.KindPuzzle,
		IssuedAt:  now.Add(-2 * time.Hour).Unix(),
		ExpiresAt: now.Add(-time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("IssueCaptchaToken(expired): %v", err)
	}
	if _, ok := svc.VerifyCaptchaToken(expired); ok {
		t.Fatal("expired captcha token verified")
	}

	userToken, err := svc.CreateUserToken(
		&model.AuthSession{Id: uuid.NewString()},
		&model.Account{Id: uuid.NewString()},
		now.Add(time.Hour),
	)
	if err != nil {
		t.Fatalf("CreateUserToken: %v", err)
	}
	if _, ok := svc.VerifyCaptchaToken(userToken); ok {
		t.Fatal("user token verified as a captcha token")
	}
	if _, ok := svc.VerifyCaptchaToken("not-a-jwt"); ok {
		t.Fatal("garbage verified as a captcha token")
	}
}
