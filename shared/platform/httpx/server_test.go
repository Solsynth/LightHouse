package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// Service middleware must reach module routes: gin snapshots a group's handler
// chain when the group is built, so middleware installed after /api would never
// run for routes modules register on it.
func TestMiddlewareRunsForAPIRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := New(Options{Middleware: []gin.HandlerFunc{
		func(c *gin.Context) {
			c.Set("service_middleware", true)
			c.Next()
		},
	}})
	srv.API().GET("/probe", func(c *gin.Context) {
		seen, _ := c.Get("service_middleware")
		if seen != true {
			c.String(http.StatusInternalServerError, "middleware did not run")
			return
		}
		c.String(http.StatusOK, "ok")
	})

	recorder := httptest.NewRecorder()
	srv.Engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/probe", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}
