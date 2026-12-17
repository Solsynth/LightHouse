package handler

import (
	"net/http"

	"src.solsynth.dev/sosys/filesystem/config"
	"src.solsynth.dev/sosys/filesystem/version"

	"github.com/gin-gonic/gin"
)

func StorageNodeVersion(c *gin.Context, cfg config.StorageNodeConfig) {
	c.JSON(http.StatusOK, gin.H{
		"version":     version.Version,
		"git_commit":  version.GitCommit,
		"api_version": version.APIVersion,
		"machine_id":  cfg.MachineID,
	})
}

func StorageNodeIdentity(c *gin.Context, cfg config.StorageNodeConfig) {
	c.JSON(http.StatusOK, gin.H{
		"machine_id": cfg.MachineID,
		"node_type":  "storage",
		"version":    version.Version,
	})
}

func StorageNodeAuthValidate(c *gin.Context, cfg config.StorageNodeConfig) {
	var req struct {
		Token string `json:"token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if cfg.AuthToken == "" || req.Token != cfg.AuthToken {
		c.JSON(http.StatusUnauthorized, gin.H{
			"valid":      false,
			"machine_id": cfg.MachineID,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"valid":      true,
		"machine_id": cfg.MachineID,
	})
}
