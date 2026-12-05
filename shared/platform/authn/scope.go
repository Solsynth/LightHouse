package authn

import (
	"strings"

	"github.com/gin-gonic/gin"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// presetScopes describe identity, not a permission. The scope filter skips
// them when matching a permission key. Mirrors PermissionScopeGate.PresetScopes
// (case-insensitive).
var presetScopes = map[string]struct{}{
	"openid":  {},
	"profile": {},
	"email":   {},
	"*":       {},
}

// MatchedScope returns the scope that permits permissionKey, if any.
//
// A token scope is a filter over the permissions the account already holds,
// never a grant: "*" matches every key (it removes the narrowing) but the
// caller must still run the permission lookup. Preset scopes permit nothing on
// their own, an exact key matches itself, and "prefix.*" matches keys under
// prefix. An empty scope list matches nothing.
func MatchedScope(scopes []string, permissionKey string) (string, bool) {
	if strings.TrimSpace(permissionKey) == "" {
		return "", false
	}
	for _, rawScope := range scopes {
		scope := strings.TrimSpace(rawScope)
		if scope == "" {
			continue
		}
		if strings.EqualFold(scope, "*") {
			return "*", true
		}
		if _, preset := presetScopes[strings.ToLower(scope)]; preset {
			continue
		}
		if strings.EqualFold(scope, permissionKey) {
			return scope, true
		}
		if strings.HasSuffix(scope, ".*") {
			prefix := scope[:len(scope)-1]
			if strings.HasPrefix(strings.ToLower(permissionKey), strings.ToLower(prefix)) {
				return scope, true
			}
		}
	}
	return "", false
}

// TokenScopeAllows reports whether scopes permit permissionKey. It is the
// filter half of a permission gate: true never authorizes by itself.
func TokenScopeAllows(scopes []string, permissionKey string) bool {
	_, ok := MatchedScope(scopes, permissionKey)
	return ok
}

// ScopeAllows reports whether the session on the request permits key.
//
// Only OAuth sessions carry an app grant, so only they are narrowed by token
// scope. Login, OIDC and API-key sessions are not filtered. This mirrors the
// stargate and metoer middleware: a token scope can never stand in for the
// account's permission node, and a wildcard scope only removes the narrowing.
func ScopeAllows(c *gin.Context, key string) bool {
	session := CurrentSession(c)
	if session == nil || session.GetType() != gen.DySessionType_DY_OAUTH {
		return true
	}
	return TokenScopeAllows(session.GetScopes(), key)
}
