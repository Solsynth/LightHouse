package app

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"srv.solsynth.dev/sosys/gateway/wsgateway"
)

// registerDebugWebsocketRoutes mounts the gin-debug-mode-only introspection
// group under /debug/ws: connection snapshots by namespace, account, and
// device. It is only wired when gin runs in debug mode.
func registerDebugWebsocketRoutes(logger *slog.Logger, r *gin.Engine, wsService *wsgateway.Service, wsPath string) {
	debugWs := r.Group("/debug/ws")
	debugWs.GET("/summary", func(c *gin.Context) {
		namespace := c.DefaultQuery("namespace", "")
		users := wsService.GetAllConnectedUserIDs(namespace)
		devices := wsService.GetAllConnectedDeviceIDs(namespace)
		c.JSON(http.StatusOK, gin.H{
			"enabled":         true,
			"path":            wsPath,
			"namespace":       namespace,
			"connectionCount": len(wsService.GetConnectionSnapshots()),
			"userCount":       len(users),
			"deviceCount":     len(devices),
			"users":           users,
			"devices":         devices,
		})
	})
	debugWs.GET("/connections", func(c *gin.Context) {
		connections := wsService.GetConnectionSnapshots()
		c.JSON(http.StatusOK, gin.H{
			"count":       len(connections),
			"connections": connections,
		})
	})
	debugWs.GET("/account/:accountId", func(c *gin.Context) {
		namespace := c.DefaultQuery("namespace", "")
		accountID := c.Param("accountId")
		devices := wsService.GetDevicesByAccount(namespace, accountID)
		c.JSON(http.StatusOK, gin.H{
			"namespace":   namespace,
			"accountId":   accountID,
			"connected":   len(devices) > 0,
			"deviceCount": len(devices),
			"devices":     devices,
		})
	})
	debugWs.GET("/device/:deviceId", func(c *gin.Context) {
		namespace := c.DefaultQuery("namespace", "")
		deviceID := c.Param("deviceId")
		accounts := wsService.GetAccountsByDevice(namespace, deviceID)
		c.JSON(http.StatusOK, gin.H{
			"namespace":    namespace,
			"deviceId":     deviceID,
			"connected":    len(accounts) > 0,
			"accountCount": len(accounts),
			"accounts":     accounts,
		})
	})

	logger.Info("Registered debug websocket endpoints under /debug/ws")
}
