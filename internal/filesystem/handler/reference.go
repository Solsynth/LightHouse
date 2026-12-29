package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"src.solsynth.dev/sosys/filesystem/database"
	"src.solsynth.dev/sosys/filesystem/service"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/auth"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
)

type fileReferenceRequest struct {
	Service    string `json:"service"`
	Situation  string `json:"situation"`
	ResourceID string `json:"resource_id"`
}

func referenceKeysFromQuery(c *gin.Context) service.FileReferenceKeys {
	return service.FileReferenceKeys{
		Service:    c.Query("service"),
		Situation:  c.Query("situation"),
		ResourceID: c.Query("resource_id"),
	}
}

func referenceKeysFromBody(c *gin.Context) (service.FileReferenceKeys, bool) {
	var req fileReferenceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, errs.New("BAD_REQUEST", err.Error(), http.StatusBadRequest))
		return service.FileReferenceKeys{}, false
	}
	return service.FileReferenceKeys{Service: req.Service, Situation: req.Situation, ResourceID: req.ResourceID}, true
}

// listFileReferences reports the live usages of one file: which services
// reference it, in which situation, for which resource.
func listFileReferences(c *gin.Context, files *service.FileService, quota *service.QuotaService) {
	result, _, ok := auth.GetAuth(c)
	if !ok {
		httpx.Fail(c, errs.New("UNAUTHORIZED", "unauthorized", http.StatusUnauthorized))
		return
	}
	file, err := getRequestedFile(c, files, c.Param("id"))
	if err != nil {
		httpx.Fail(c, errs.New("NOT_FOUND", err.Error(), http.StatusNotFound))
		return
	}
	if !canReadFile(c, files, quota, result.Account, result.Session, file) {
		httpx.Fail(c, errs.New("FORBIDDEN", "forbidden", http.StatusForbidden))
		return
	}
	refs, err := files.ListFileReferences(c.Request.Context(), file.ID)
	if err != nil {
		httpx.Fail(c, errs.New("INTERNAL_ERROR", err.Error(), http.StatusInternalServerError))
		return
	}
	if refs == nil {
		refs = []database.FileReference{}
	}
	c.JSON(http.StatusOK, refs)
}

// createFileReference records that a service uses this file in a situation
// for a resource. Idempotent per (file, service, situation, resource).
func createFileReference(c *gin.Context, files *service.FileService, quota *service.QuotaService) {
	_, _, ok := auth.GetAuth(c)
	if !ok {
		httpx.Fail(c, errs.New("UNAUTHORIZED", "unauthorized", http.StatusUnauthorized))
		return
	}
	file, err := getRequestedFile(c, files, c.Param("id"))
	if err != nil {
		httpx.Fail(c, errs.New("NOT_FOUND", err.Error(), http.StatusNotFound))
		return
	}
	if !hasFilePermission(c, files, file, service.PermWrite) {
		httpx.Fail(c, errs.New("FORBIDDEN", "forbidden", http.StatusForbidden))
		return
	}
	keys, ok := referenceKeysFromBody(c)
	if !ok {
		return
	}
	refs, err := files.CreateFileReferences(c.Request.Context(), []string{file.ID}, keys)
	if err != nil {
		httpx.Fail(c, errs.New("BAD_REQUEST", err.Error(), http.StatusBadRequest))
		return
	}
	c.JSON(http.StatusOK, refs)
}

// deleteFileReference removes the file's usage matching the query's
// service/situation/resource_id. The service and situation are required.
func deleteFileReference(c *gin.Context, files *service.FileService, quota *service.QuotaService) {
	_, _, ok := auth.GetAuth(c)
	if !ok {
		httpx.Fail(c, errs.New("UNAUTHORIZED", "unauthorized", http.StatusUnauthorized))
		return
	}
	file, err := getRequestedFile(c, files, c.Param("id"))
	if err != nil {
		httpx.Fail(c, errs.New("NOT_FOUND", err.Error(), http.StatusNotFound))
		return
	}
	if !hasFilePermission(c, files, file, service.PermWrite) {
		httpx.Fail(c, errs.New("FORBIDDEN", "forbidden", http.StatusForbidden))
		return
	}
	removed, err := files.DeleteFileReferences(c.Request.Context(), file.ID, referenceKeysFromQuery(c))
	if err != nil {
		httpx.Fail(c, errs.New("BAD_REQUEST", err.Error(), http.StatusBadRequest))
		return
	}
	c.JSON(http.StatusOK, gin.H{"removed": removed})
}

// deleteResourceReferences releases every file a (service, situation,
// resource) triple used. This is the entity teardown shape: a deleted
// message, post, or profile drops its usages without naming each file.
func deleteResourceReferences(c *gin.Context, files *service.FileService) {
	_, _, ok := auth.GetAuth(c)
	if !ok {
		httpx.Fail(c, errs.New("UNAUTHORIZED", "unauthorized", http.StatusUnauthorized))
		return
	}
	keys := referenceKeysFromQuery(c)
	if strings.TrimSpace(keys.ResourceID) == "" {
		httpx.Fail(c, errs.New("BAD_REQUEST", "resource_id is required", http.StatusBadRequest))
		return
	}
	removed, err := files.DeleteFileReferences(c.Request.Context(), "", keys)
	if err != nil {
		httpx.Fail(c, errs.New("BAD_REQUEST", err.Error(), http.StatusBadRequest))
		return
	}
	c.JSON(http.StatusOK, gin.H{"removed": removed})
}
