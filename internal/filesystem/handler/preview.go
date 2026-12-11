package handler

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"src.solsynth.dev/sosys/filesystem/database"
	"src.solsynth.dev/sosys/filesystem/service"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/auth"
)

// Preview kinds name the browser surface a file opens in. They are the
// contract between the API and every client that can only render some formats;
// the web console's `previewMode` mirrors these names.
const (
	previewKindImage  = "image"
	previewKindVideo  = "video"
	previewKindAudio  = "audio"
	previewKindPDF    = "pdf"
	previewKindOffice = "office"
	previewKindText   = "text"
	previewKindNone   = "none"
)

var previewKindOrder = []string{
	previewKindImage,
	previewKindVideo,
	previewKindAudio,
	previewKindPDF,
	previewKindOffice,
	previewKindText,
}

// previewExtensions groups the suffixes the console's in-browser readers
// accept. MIME families cover images, video and audio even when a file has no
// useful extension.
var previewExtensions = map[string][]string{
	previewKindImage: {
		"png", "jpg", "jpeg", "gif", "webp", "avif", "heic", "svg", "bmp", "tif", "tiff",
	},
	previewKindVideo: {"mp4", "mov", "mkv", "webm", "avi", "m4v", "mpg", "mpeg"},
	previewKindAudio: {"mp3", "flac", "wav", "ogg", "m4a", "aac", "opus"},
	previewKindPDF:   {"pdf"},
	previewKindOffice: {
		"docx", "xlsx", "pptx",
	},
	previewKindText: {
		"js", "ts", "tsx", "jsx", "vue", "py", "go", "rs", "rb", "java", "kt", "c", "h",
		"cpp", "cs", "sh", "zsh", "sql", "css", "scss", "html", "yaml", "yml", "toml",
		"json", "xml", "csv", "tsv", "parquet", "ndjson", "txt", "md", "markdown", "log",
		"ini", "conf", "env",
	},
}

func init() {
	// A suffix belongs to one kind. A later family cannot silently take over a
	// format an earlier one already claims.
	seen := make(map[string]bool)
	for _, kind := range previewKindOrder {
		next := make([]string, 0, len(previewExtensions[kind]))
		for _, extension := range previewExtensions[kind] {
			if seen[extension] {
				continue
			}
			seen[extension] = true
			next = append(next, extension)
		}
		previewExtensions[kind] = next
	}
}

// previewKindFor mirrors the console's preview routing on the server so a host
// can learn whether an address can render a file before it opens one.
func previewKindFor(file *database.CloudFile) string {
	if file == nil || file.IsFolder {
		return previewKindNone
	}
	mime := strings.ToLower(file.ResponseMimeType())
	switch {
	case strings.HasPrefix(mime, "image/"):
		return previewKindImage
	case strings.HasPrefix(mime, "video/"):
		return previewKindVideo
	case strings.HasPrefix(mime, "audio/"):
		return previewKindAudio
	}

	extension := strings.TrimPrefix(strings.ToLower(filepath.Ext(file.Name)), ".")
	for _, kind := range previewKindOrder {
		for _, candidate := range previewExtensions[kind] {
			if extension == candidate {
				return kind
			}
		}
	}
	return previewKindNone
}

type previewCapabilitiesResponse struct {
	// Route is the console's client-side address, with `{id}` as the placeholder.
	Route string `json:"route"`
	// URLTemplate is the same address on the origin that answered this request.
	URLTemplate string `json:"url_template"`
	// Auth tells a native host how to authorize the preview request.
	Auth string `json:"auth"`
	// Kinds are the surfaces a client can expect from this deployment.
	Kinds []string `json:"kinds"`
	// Extensions maps each kind to the suffixes that select it.
	Extensions map[string][]string `json:"extensions"`
}

type filePreviewResponse struct {
	FileID      string `json:"file_id"`
	Name        string `json:"name"`
	MimeType    string `json:"mime_type"`
	Kind        string `json:"kind"`
	Previewable bool   `json:"previewable"`
	URL         string `json:"url"`
}

// @Summary Preview capabilities
// @Description Tells a client which preview address and formats this deployment offers. Public.
// @Tags files
// @Produce json
// @Success 200 {object} map[string]any
// @Router /api/preview [get]
func previewCapabilities(c *gin.Context) {
	c.JSON(http.StatusOK, previewCapabilitiesResponse{
		Route:       "/preview/{id}",
		URLTemplate: previewURL(c, "{id}"),
		Auth:        "authorization",
		Kinds:       previewKindOrder,
		Extensions:  previewExtensions,
	})
}

// @Summary Describe a file's preview
// @Description Returns the preview kind and full-screen address for one file. Anonymous callers only reach public files.
// @Tags files
// @Produce json
// @Param id path string true "File ID"
// @Success 200 {object} map[string]any
// @Failure 401 {object} map[string]any
// @Failure 403 {object} map[string]any
// @Failure 404 {object} map[string]any
// @Router /api/files/{id}/preview [get]
func filePreview(c *gin.Context, files *service.FileService, quota *service.QuotaService) {
	file, err := getRequestedFile(c, files, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	result, _, authenticated := auth.GetAuth(c)
	if authenticated {
		if !canReadFile(c, files, quota, result.Account, result.Session, file) {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
			return
		}
	} else if !canReadFile(c, files, quota, nil, nil, file) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	kind := previewKindFor(file)
	c.JSON(http.StatusOK, filePreviewResponse{
		FileID:      file.ID,
		Name:        file.Name,
		MimeType:    file.ResponseMimeType(),
		Kind:        kind,
		Previewable: kind != previewKindNone,
		URL:         previewURL(c, file.ID),
	})
}

// previewURL builds the absolute address a native host can open in its
// webview. A gateway in front may terminate TLS, so the forwarded scheme and
// host win over the socket values.
func previewURL(c *gin.Context, id string) string {
	// `{id}` is the documented template, not a file id; escaping it would
	// hand clients a percent-encoded placeholder.
	suffix := id
	if id != "{id}" {
		suffix = url.PathEscape(id)
	}
	return requestOrigin(c) + "/preview/" + suffix
}

func requestOrigin(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if forwarded := firstForwardedValue(c.GetHeader("X-Forwarded-Proto")); forwarded != "" {
		scheme = forwarded
	}
	host := c.Request.Host
	if forwarded := firstForwardedValue(c.GetHeader("X-Forwarded-Host")); forwarded != "" {
		host = forwarded
	}
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func firstForwardedValue(value string) string {
	if value == "" {
		return ""
	}
	first, _, _ := strings.Cut(value, ",")
	return strings.TrimSpace(first)
}
