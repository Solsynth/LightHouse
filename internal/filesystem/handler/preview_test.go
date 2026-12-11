package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/filesystem/config"
	"src.solsynth.dev/sosys/filesystem/database"
	"src.solsynth.dev/sosys/filesystem/service"
)

func previewTestRouter(t *testing.T, db *gorm.DB, accountID *uuid.UUID) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if accountID != nil {
		r.Use(testAuthMiddleware(*accountID))
	}
	files := service.NewFileService(&database.DB{DB: db}, nil)
	RegisterRoutes(r, Deps{
		Config: &config.Config{},
		Files:  files,
		Tasks:  service.NewTaskService(&database.DB{DB: db}),
		Quota:  service.NewQuotaService(&database.DB{DB: db}),
	})
	return r
}

func TestPreviewCapabilitiesIsPublicAndNamesTheRoute(t *testing.T) {
	db := openHandlerTestDB(t)
	r := previewTestRouter(t, db, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/preview", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "fs.example.test")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body previewCapabilitiesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Route != "/preview/{id}" {
		t.Fatalf("route = %q, want /preview/{id}", body.Route)
	}
	if body.URLTemplate != "https://fs.example.test/preview/{id}" {
		t.Fatalf("url_template = %q", body.URLTemplate)
	}
	if body.Auth != "authorization" {
		t.Fatalf("auth = %q, want authorization", body.Auth)
	}
	for kind, extensions := range previewExtensions {
		got, ok := body.Extensions[kind]
		if !ok || len(got) != len(extensions) {
			t.Fatalf("extensions[%q] = %v, want %v", kind, got, extensions)
		}
	}
}

func TestFilePreviewNeedsReadAccess(t *testing.T) {
	db := openHandlerTestDB(t, &database.CloudFile{}, &database.FileObject{}, &database.FilePool{}, &database.FilePermission{})
	owner := uuid.New()
	file := database.CloudFile{
		ID:        database.NewID(),
		Name:      "brief.pdf",
		AccountID: owner,
		Indexed:   true,
	}
	if err := db.Create(&file).Error; err != nil {
		t.Fatalf("create file: %v", err)
	}

	anonymous := previewTestRouter(t, db, nil)
	rec := httptest.NewRecorder()
	anonymous.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/files/"+file.ID+"/preview", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want %d; body = %s", rec.Code, http.StatusUnauthorized, rec.Body.String())
	}

	other := uuid.New()
	signedIn := previewTestRouter(t, db, &other)
	rec = httptest.NewRecorder()
	signedIn.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/files/"+file.ID+"/preview", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("other account status = %d, want %d; body = %s", rec.Code, http.StatusForbidden, rec.Body.String())
	}

	// Publishing makes the same descriptor reachable without a session.
	publishFile(t, db, file.ID)
	rec = httptest.NewRecorder()
	anonymous.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/files/"+file.ID+"/preview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("public status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var public filePreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &public); err != nil {
		t.Fatalf("decode public descriptor: %v", err)
	}
	if public.Kind != previewKindPDF || !public.Previewable {
		t.Fatalf("public descriptor = %+v, want a previewable PDF", public)
	}
	if want := "http://example.com/preview/" + file.ID; public.URL != want {
		t.Fatalf("url = %q, want %q", public.URL, want)
	}
}

func TestPreviewKindByExtensionAndMime(t *testing.T) {
	cases := []struct {
		file *database.CloudFile
		want string
	}{
		{&database.CloudFile{Name: "brief.pdf", Object: &database.FileObject{MimeType: "application/pdf"}}, previewKindPDF},
		{&database.CloudFile{Name: "brief.DOCX"}, previewKindOffice},
		{&database.CloudFile{Name: "book.xlsx"}, previewKindOffice},
		{&database.CloudFile{Name: "talk.pptx"}, previewKindOffice},
		{&database.CloudFile{Name: "notes.md"}, previewKindText},
		{&database.CloudFile{Name: "archive.bin"}, previewKindNone},
		{&database.CloudFile{Name: "folder", IsFolder: true}, previewKindNone},
		{&database.CloudFile{Name: "shot", Object: &database.FileObject{MimeType: "image/png"}}, previewKindImage},
	}
	for _, test := range cases {
		if got := previewKindFor(test.file); got != test.want {
			t.Fatalf("previewKindFor(%q) = %q, want %q", test.file.Name, got, test.want)
		}
	}
}
