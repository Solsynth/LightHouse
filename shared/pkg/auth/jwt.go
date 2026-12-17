package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// IsApiKeyToken checks if a JWT token represents an API key (bot token)
// by inspecting the "type" claim. Returns true if type == "api_key".
func IsApiKeyToken(token string) bool {
	claims, ok := parseJWTPayload(token)
	if !ok {
		return false
	}
	t, _ := claims["type"].(string)
	return t == "api_key"
}

// ExtractSessionIDFromJWT parses a JWT (without signature validation) and returns
// the session ID from the "jti" or "sid" claim. Returns empty string if the token
// is not a valid JWT or has no session claims.
func ExtractSessionIDFromJWT(token string) string {
	claims, ok := parseJWTPayload(token)
	if !ok {
		return ""
	}
	if jti, _ := claims["jti"].(string); jti != "" {
		return jti
	}
	if sid, _ := claims["sid"].(string); sid != "" {
		return sid
	}
	return ""
}

// ExtractScopesFromJWT parses a JWT (without signature validation) and returns
// the scopes from the "scope" or "scp" claim. The claim can be a
// space-separated string or a list of strings.
func ExtractScopesFromJWT(token string) []string {
	claims, ok := parseJWTPayload(token)
	if !ok {
		return nil
	}

	var parts []string
	raw := claims["scope"]
	if raw == nil {
		raw = claims["scp"]
	}
	switch v := raw.(type) {
	case string:
		parts = strings.Fields(v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
	}

	seen := make(map[string]struct{})
	var scopes []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, exists := seen[part]; !exists {
			seen[part] = struct{}{}
			scopes = append(scopes, part)
		}
	}
	return scopes
}

// scopePresetNames describe identity, not a permission; they never match a
// claim on their own. Mirrors the scope filter used across the fleet.
var scopePresetNames = map[string]struct{}{
	"openid":  {},
	"profile": {},
	"email":   {},
}

// ScopesAllowClaim reports whether a scope list permits the named claim using
// the fleet's scope filter semantics: "*" matches everything, "prefix.*"
// matches dotted children, an exact name matches itself (case-insensitive).
func ScopesAllowClaim(scopes []string, name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	for _, rawScope := range scopes {
		scope := strings.TrimSpace(rawScope)
		if scope == "" {
			continue
		}
		if scope == "*" {
			return true
		}
		if _, preset := scopePresetNames[strings.ToLower(scope)]; preset {
			continue
		}
		if strings.EqualFold(scope, name) {
			return true
		}
		if strings.HasSuffix(scope, ".*") {
			prefix := scope[:len(scope)-1]
			if strings.HasPrefix(strings.ToLower(name), strings.ToLower(prefix)) {
				return true
			}
		}
	}
	return false
}

// claimKeyMatches reports whether a claim key permits name: exact match or a
// wildcard key ("*" or "prefix.*").
func claimKeyMatches(key, name string) bool {
	if strings.EqualFold(key, name) || key == "*" {
		return true
	}
	if strings.HasSuffix(key, ".*") {
		prefix := key[:len(key)-1]
		return strings.HasPrefix(strings.ToLower(name), strings.ToLower(prefix))
	}
	return false
}

func truthyClaimValue(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return v != "" && v != "false" && v != "0"
	case float64:
		return v != 0
	case []any:
		return len(v) > 0
	default:
		return false
	}
}

// HasClaimFromJWT parses a JWT (without signature validation) and reports
// whether the token grants the named claim. A token grants it through:
//   - a top-level claim of that name with a truthy value (true boolean,
//     non-empty string other than "false"/"0", non-zero number, non-empty
//     list), or a wildcard claim key ("*" / "prefix.*") with a truthy value;
//   - a matching entry in the "scope"/"scp" claim, with the fleet's scope
//     filter semantics ("*" matches everything, "prefix.*" matches dotted
//     children).
//
// Tokens that are not valid JWTs never match. Callers should also check the
// authenticated session's scopes (see ScopesAllowClaim): API-key and custom
// app tokens carry their grants on the session, not the JWT.
func HasClaimFromJWT(token string, name string) bool {
	if name == "" {
		return false
	}
	claims, ok := parseJWTPayload(token)
	if !ok {
		return false
	}
	for key, value := range claims {
		if claimKeyMatches(key, name) && truthyClaimValue(value) {
			return true
		}
	}
	return ScopesAllowClaim(ExtractScopesFromJWT(token), name)
}

// TokenHash returns the hex-encoded SHA256 hash of the token string.
// Used as a cache key fallback for non-JWT tokens.
func TokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// parseJWTPayload decodes the payload segment of a JWT without validating
// the signature. Returns the claims map and true on success.
func parseJWTPayload(token string) (map[string]any, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, false
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, false
	}
	return claims, true
}
