package captcha

import "time"

// DefaultTokenTTL bounds how long an accepted challenge's unified proof token
// can be reused. Override with [captcha] tokenLifetime.
const DefaultTokenTTL = 10 * time.Minute

// Standard actions bound into unified captcha tokens. A token minted for one
// action is rejected by another flow that names a different expected action.
const (
	ActionSignup        = "signup"
	ActionRecover       = "recover"
	ActionPasswordReset = "password_reset"
	ActionCheckin       = "checkin"
	ActionVerify        = "verify"
)

// UnifiedClaims is Stargate's provider-independent captcha proof. It is
// signed as a JWT (type="captcha", same issuer/audience/key as the fleet auth
// tokens) so Blade can validate it statelessly and use the claims for risk
// control:
//   - jti: unique token id for replay/rate-limit bookkeeping
//   - provider/kind: which captcha solved the challenge (cap/pow or a puzzle)
//   - action: the flow the proof was minted for (empty means generic)
//   - ip: client address at verification time, for risk scoring/binding
//   - iat/exp: issue and expiry timestamps
type UnifiedClaims struct {
	ID        string `json:"jti"`
	Subject   string `json:"sub,omitempty"`
	Provider  string `json:"provider"`
	Kind      Kind   `json:"kind"`
	Action    string `json:"action,omitempty"`
	IP        string `json:"ip,omitempty"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// ExpiresAtTime returns the token expiry as a UTC time.
func (c UnifiedClaims) ExpiresAtTime() time.Time {
	return time.Unix(c.ExpiresAt, 0).UTC()
}

// IssuedToken is the result of exchanging a provider token for a unified
// proof token. Token is empty when the deployment opted out of captcha or no
// token codec is wired in a minimal test/embedding.
type IssuedToken struct {
	Token  string
	Claims UnifiedClaims
}

// ExpiresIn reports the remaining lifetime in whole seconds for a token issued
// at expiresAt.
func (t IssuedToken) ExpiresIn(now time.Time) int64 {
	if t.Claims.ExpiresAt == 0 {
		return 0
	}
	seconds := t.Claims.ExpiresAt - now.Unix()
	if seconds < 0 {
		return 0
	}
	return seconds
}

// TokenCodec signs and verifies unified captcha proof tokens. auth.JWTService
// implements it with the fleet RS256 key so Blade can verify the result with
// the same public key it already trusts.
type TokenCodec interface {
	IssueCaptchaToken(claims UnifiedClaims) (string, error)
	VerifyCaptchaToken(token string) (UnifiedClaims, bool)
}

// VerifyOptions carries per-request verification context.
type VerifyOptions struct {
	Provider string
	RemoteIP string
	// Action is the unified token action: minted when exchanging a provider
	// token, and checked against an existing unified token when present.
	Action string
	// ProviderAction is sent to providers that support action binding (Cap).
	ProviderAction string
	// Subject optionally binds the unified token to an account id.
	Subject string
}
