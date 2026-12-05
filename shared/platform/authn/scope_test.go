package authn

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

func TestMatchedScope(t *testing.T) {
	cases := []struct {
		name   string
		scopes []string
		key    string
		want   bool
	}{
		{"empty", nil, "library.sync", false},
		{"preset only", []string{"openid", "profile", "email"}, "library.sync", false},
		{"exact", []string{"library.sync"}, "library.sync", true},
		{"case insensitive", []string{"Library.Sync"}, "library.sync", true},
		{"wildcard prefix", []string{"library.*"}, "library.sync", true},
		{"wildcard prefix does not cross domains", []string{"library.*"}, "music.scrobble", false},
		{"full wildcard", []string{"*"}, "library.sync", true},
		{"mismatch", []string{"posts.create"}, "library.sync", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TokenScopeAllows(tc.scopes, tc.key); got != tc.want {
				t.Fatalf("TokenScopeAllows(%v, %q) = %v, want %v", tc.scopes, tc.key, got, tc.want)
			}
		})
	}
}

func TestScopeAllowsOnlyNarrowsOAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newContext := func(session *gen.DyAuthSession) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		if session != nil {
			c.Set(ContextKeySession, session)
		}
		return c
	}

	if !ScopeAllows(newContext(nil), "library.sync") {
		t.Fatal("anonymous/login request without a session must not be scope-filtered")
	}
	if !ScopeAllows(newContext(&gen.DyAuthSession{Type: gen.DySessionType_DY_LOGIN}), "library.sync") {
		t.Fatal("login sessions must not be scope-filtered")
	}
	if !ScopeAllows(newContext(&gen.DyAuthSession{Type: gen.DySessionType_DY_API_KEY}), "library.sync") {
		t.Fatal("api-key sessions must not be scope-filtered")
	}
	if ScopeAllows(newContext(&gen.DyAuthSession{Type: gen.DySessionType_DY_OAUTH}), "library.sync") {
		t.Fatal("an OAuth session with no scopes must be denied")
	}
	if ScopeAllows(newContext(&gen.DyAuthSession{Type: gen.DySessionType_DY_OAUTH, Scopes: []string{"openid"}}), "library.sync") {
		t.Fatal("preset scopes must not permit a permission key")
	}
	if !ScopeAllows(newContext(&gen.DyAuthSession{Type: gen.DySessionType_DY_OAUTH, Scopes: []string{"library.*"}}), "library.sync") {
		t.Fatal("an OAuth session with a matching prefix scope must pass")
	}
}

func TestRequirePermissionRejectsScopeOmittedByOAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name      string
		session   *gen.DyAuthSession
		superuser bool
		want      int
	}{
		{
			name:      "oauth scope omits key",
			session:   &gen.DyAuthSession{Type: gen.DySessionType_DY_OAUTH, Scopes: []string{"openid"}},
			superuser: true,
			want:      http.StatusForbidden,
		},
		{
			name:      "oauth wildcard and superuser",
			session:   &gen.DyAuthSession{Type: gen.DySessionType_DY_OAUTH, Scopes: []string{"*"}},
			superuser: true,
			want:      http.StatusOK,
		},
		{
			name:      "login session empty scopes and superuser",
			session:   &gen.DyAuthSession{Type: gen.DySessionType_DY_LOGIN},
			superuser: true,
			want:      http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			c.Set(ContextKeyUser, &gen.DyAccount{Id: "00000000-0000-0000-0000-000000000001", IsSuperuser: tc.superuser})
			c.Set(ContextKeySession, tc.session)

			(&Service{}).RequirePermission("library.sync")(c)
			if c.Writer.Status() != tc.want {
				t.Fatalf("status = %d, want %d", c.Writer.Status(), tc.want)
			}
		})
	}
}
