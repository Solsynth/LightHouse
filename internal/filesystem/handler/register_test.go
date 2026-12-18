package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
)

// RegisterRoutes mounts every HTTP surface for handler tests that exercise
// the full route table; production modules mount individual Register* funcs.
func RegisterRoutes(r *gin.Engine, d Deps) {
	RegisterFileRoutes(r, d)
	RegisterContentEditRoutes(r, d)
	RegisterUploadRoutes(r, d)
	RegisterPoolRoutes(r, d)
	RegisterBillingRoutes(r, d)
	RegisterAccountRoutes(r, d)
	RegisterS3TokenRoutes(r, d)
	RegisterNodeRoutes(r, d)
	RegisterStorageAdminRoutes(r, d)
	RegisterReanalysisRoutes(r, d)
	RegisterStorageNodeRoutes(r, d)
	if d.Config.WebDAV.Enabled {
		RegisterWebDAVRoutes(r, d)
	}
	if d.Wopi != nil {
		RegisterWOPIRoutes(r, d)
	}
	r.NoRoute(func(c *gin.Context) { httpx.Fail(c, errs.New("NOT_FOUND", "not found", http.StatusNotFound)) })
}
