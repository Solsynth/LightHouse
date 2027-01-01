package realmctl

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// TestRegisterMountsPermissionAndGroupRoutes guards the new key-based grant
// and group routes against accidental removal or a gin wildcard conflict.
func TestRegisterMountsPermissionAndGroupRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Register(engine.Group("/api"), Deps{})
	mounted := make(map[string]bool)
	for _, route := range engine.Routes() {
		mounted[route.Method+" "+route.Path] = true
	}
	want := []string{
		"GET /api/realms/permissions/effective",
		"GET /api/realms/:slug/permissions/effective",
		"GET /api/realms/:slug/permissions/grants/roles",
		"PUT /api/realms/:slug/permissions/grants/roles/:roleLevel",
		"GET /api/realms/:slug/permissions/grants/users/:accountId",
		"PUT /api/realms/:slug/permissions/grants/users/:accountId",
		"GET /api/realms/:slug/permissions/grants/groups/:groupId",
		"PUT /api/realms/:slug/permissions/grants/groups/:groupId",
		"GET /api/realms/:slug/groups",
		"POST /api/realms/:slug/groups",
		"GET /api/realms/:slug/groups/:groupId",
		"PATCH /api/realms/:slug/groups/:groupId",
		"DELETE /api/realms/:slug/groups/:groupId",
		"GET /api/realms/:slug/groups/:groupId/members",
		"POST /api/realms/:slug/groups/:groupId/members",
		"DELETE /api/realms/:slug/groups/:groupId/members/:accountId",
		// legacy flag endpoints stay mounted for existing clients
		"GET /api/realms/:slug/permissions/roles",
		"POST /api/realms/:slug/permissions/roles",
		"GET /api/realms/:slug/permissions/users/:accountId",
		"POST /api/realms/:slug/permissions/users",
	}
	for _, route := range want {
		if !mounted[route] {
			t.Errorf("route %s is not mounted", route)
		}
	}
}
