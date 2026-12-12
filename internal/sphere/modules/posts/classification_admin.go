package posts

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/authn"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

type classificationAdminItem struct {
	PostID             string     `json:"post_id"`
	Title              string     `json:"title,omitempty"`
	Slug               *string    `json:"slug,omitempty"`
	Status             string     `json:"status"`
	Model              *string    `json:"model,omitempty"`
	Confidence         *float64   `json:"confidence,omitempty"`
	Categories         []string   `json:"categories"`
	AppliedCategoryIDs []string   `json:"applied_category_ids"`
	Error              *string    `json:"error,omitempty"`
	Attempts           int        `json:"attempts"`
	ClassifiedAt       *time.Time `json:"classified_at,omitempty"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func (h *handler) registerClassificationAdminRoutes(host *module.Host[core.Services]) {
	api := host.API
	moderate := host.Core.Auth.RequirePermission("posts.moderate")
	api.GET("/admin/post-classifications", authn.RequireAuth(), moderate, h.adminListClassifications)
	api.POST("/admin/post-classifications/:postId/retry", authn.RequireAuth(), moderate, h.adminRetryClassification)
}

func (h *handler) adminListClassifications(c *gin.Context) {
	ctx := c.Request.Context()
	offset, take := paginate(c, 50, 200)
	query := h.db.WithContext(ctx).Model(&store.PostClassificationEntity{})
	if raw := strings.TrimSpace(c.Query("status")); raw != "" {
		if status, ok := parseClassificationStatus(raw); ok {
			query = query.Where("status = ?", status)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		httpx.Internal(c)
		return
	}
	var rows []store.PostClassificationEntity
	if err := query.Order("updated_at DESC").Offset(offset).Limit(take).Find(&rows).Error; err != nil {
		httpx.Internal(c)
		return
	}
	postIDs := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		postIDs = append(postIDs, rows[i].PostID)
	}
	posts := map[uuid.UUID]store.PostEntity{}
	if len(postIDs) > 0 {
		var entities []store.PostEntity
		if err := h.db.WithContext(ctx).Where("id IN ?", postIDs).Find(&entities).Error; err == nil {
			for i := range entities {
				posts[entities[i].ID] = entities[i]
			}
		}
	}
	items := make([]classificationAdminItem, 0, len(rows))
	for i := range rows {
		item := classificationAdminItem{
			PostID:             rows[i].PostID.String(),
			Status:             classificationStatusName(rows[i].Status),
			Model:              rows[i].Model,
			Confidence:         rows[i].Confidence,
			Categories:         decodeStringList(rows[i].CategorySlugs),
			AppliedCategoryIDs: uuidStrings(decodeUUIDList(rows[i].AppliedCategoryIDs)),
			Error:              rows[i].Error,
			Attempts:           rows[i].Attempts,
			ClassifiedAt:       rows[i].ClassifiedAt,
			UpdatedAt:          rows[i].UpdatedAt,
		}
		if ent, ok := posts[rows[i].PostID]; ok {
			item.Title = classificationTitle(&ent)
			item.Slug = ent.Slug
		}
		items = append(items, item)
	}
	httpx.List(c, items, total)
}

func (h *handler) adminRetryClassification(c *gin.Context) {
	ctx := c.Request.Context()
	id, ok := parseUUID(c.Param("postId"))
	if !ok {
		httpx.NotFound(c, "Post not found.")
		return
	}
	var ent store.PostEntity
	if err := h.db.WithContext(ctx).Where("id = ?", id).First(&ent).Error; err != nil {
		httpx.NotFound(c, "Post not found.")
		return
	}
	h.resetClassification(ctx, id)
	h.enqueueClassification(id)
	httpx.OK(c, gin.H{"post_id": id, "queued": h.classifier != nil})
}

func parseClassificationStatus(raw string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending":
		return classificationPending, true
	case "classified":
		return classificationClassified, true
	case "uncategorized":
		return classificationUncategorized, true
	case "skipped":
		return classificationSkipped, true
	case "failed":
		return classificationFailed, true
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, false
	}
	return value, true
}

func classificationStatusName(status int) string {
	switch status {
	case classificationClassified:
		return "classified"
	case classificationUncategorized:
		return "uncategorized"
	case classificationSkipped:
		return "skipped"
	case classificationFailed:
		return "failed"
	default:
		return "pending"
	}
}

func decodeStringList(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	values := make([]string, 0)
	if err := json.Unmarshal(raw, &values); err != nil {
		return []string{}
	}
	return values
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}
