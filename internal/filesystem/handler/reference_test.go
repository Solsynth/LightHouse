package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/filesystem/config"
	"src.solsynth.dev/sosys/filesystem/database"
	"src.solsynth.dev/sosys/filesystem/service"
)

func referenceTestRouter(t *testing.T, db *gorm.DB, accountID uuid.UUID) http.Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	files := service.NewFileService(&database.DB{DB: db}, nil)
	r := gin.New()
	r.Use(testAuthMiddleware(accountID))
	RegisterRoutes(r, Deps{
		Config: &config.Config{},
		Files:  files,
		Tasks:  service.NewTaskService(&database.DB{DB: db}),
		Quota:  service.NewQuotaService(&database.DB{DB: db}),
	})
	return r
}

func TestFileReferenceHTTPRoundTrip(t *testing.T) {
	db := openHandlerTestDB(t,
		&database.CloudFile{}, &database.FileObject{}, &database.FilePool{},
		&database.FilePermission{}, &database.CloudFileFavorite{}, &database.FileReference{},
	)
	accountID := uuid.New()
	file := database.CloudFile{ID: database.NewID(), Name: "photo.png", AccountID: accountID, Indexed: true}
	if err := db.Create(&file).Error; err != nil {
		t.Fatalf("create file: %v", err)
	}
	r := referenceTestRouter(t, db, accountID)

	create := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/files/"+file.ID+"/references",
		strings.NewReader(`{"service":"messager","situation":"message.attachment","resource_id":"msg-1"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(create, req)
	if create.Code != http.StatusOK {
		t.Fatalf("create status = %d, body = %s", create.Code, create.Body.String())
	}

	listed := httptest.NewRecorder()
	r.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/api/files/"+file.ID+"/references", nil))
	if listed.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", listed.Code, listed.Body.String())
	}
	var refs []database.FileReference
	if err := json.Unmarshal(listed.Body.Bytes(), &refs); err != nil {
		t.Fatalf("decode references: %v", err)
	}
	if len(refs) != 1 || refs[0].Service != "messager" || refs[0].ResourceID != "msg-1" {
		t.Fatalf("references = %+v, want one messager/msg-1 row", refs)
	}

	// Entity teardown releases every file of the triple.
	release := httptest.NewRecorder()
	r.ServeHTTP(release, httptest.NewRequest(http.MethodDelete,
		"/api/files/references?service=messager&situation=message.attachment&resource_id=msg-1", nil))
	if release.Code != http.StatusOK {
		t.Fatalf("release status = %d, body = %s", release.Code, release.Body.String())
	}
	var result struct {
		Removed int64 `json:"removed"`
	}
	if err := json.Unmarshal(release.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode release: %v", err)
	}
	if result.Removed != 1 {
		t.Fatalf("removed = %d, want 1", result.Removed)
	}

	// A malformed teardown without resource_id is rejected.
	bad := httptest.NewRecorder()
	r.ServeHTTP(bad, httptest.NewRequest(http.MethodDelete,
		"/api/files/references?service=messager&situation=message.attachment", nil))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("malformed release status = %d, want 400", bad.Code)
	}
}
