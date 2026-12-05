package posts

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/ports"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/linkpreview"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
)

// queuePostLinkPreview expands the links in a moment in the background, the
// way DysonNetwork.Sphere's CreateLinkPreviewAsync did after a post write.
func (h *handler) queuePostLinkPreview(ent *store.PostEntity) {
	if ent == nil || ent.Type != int(model.PostTypeMoment) || ent.Content == nil {
		return
	}
	if len(linkpreview.ExtractURLs(strings.TrimSpace(*ent.Content), 1, h.siteURL())) == 0 {
		return
	}
	if _, ok := module.Get[ports.Reader](h.ports, ports.PortReader); !ok {
		return
	}
	postID := ent.ID
	go h.enrichPostLinkPreview(postID)
}

// enrichPostLinkPreview appends the scraped link embeds to the post's metadata.
// It reloads the row so a slow scrape never clobbers a newer edit.
func (h *handler) enrichPostLinkPreview(postID uuid.UUID) {
	reader, ok := module.Get[ports.Reader](h.ports, ports.PortReader)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var ent store.PostEntity
	if err := h.db.WithContext(ctx).Where("id = ?", postID).First(&ent).Error; err != nil {
		return
	}
	if ent.Type != int(model.PostTypeMoment) || ent.Content == nil {
		return
	}
	urls := linkpreview.ExtractURLs(*ent.Content, 3, h.siteURL())
	if len(urls) == 0 {
		return
	}

	metadata := map[string]any{}
	if len(ent.Metadata) > 0 {
		if err := json.Unmarshal(ent.Metadata, &metadata); err != nil {
			metadata = map[string]any{}
		}
	}
	embeds := embedList(metadata)
	added := false
	for _, rawURL := range urls {
		if hasPreviewURL(embeds, rawURL) {
			continue
		}
		preview, err := reader.GetLinkPreview(ctx, rawURL)
		if err != nil {
			h.log.Debug("posts: link preview failed", "post", postID, "url", rawURL, "error", err)
			continue
		}
		// The reader returns the page's canonical URL, which can differ from
		// the link in the post. Skip it if an earlier run stored that URL.
		if hasPreviewURL(embeds, preview.URL) {
			continue
		}
		embeds = append(embeds, linkpreview.Embed(linkpreview.Preview{
			URL:         preview.URL,
			Title:       stringValue(preview.Title),
			Description: stringValue(preview.Description),
			ImageURL:    stringValue(preview.Image),
			FaviconURL:  stringValue(preview.Icon),
			SiteName:    stringValue(preview.SiteName),
			ContentType: stringValue(preview.Type),
		}))
		added = true
	}
	if !added {
		return
	}

	metadata["embeds"] = embeds
	raw, err := json.Marshal(metadata)
	if err != nil {
		return
	}
	if err := h.db.WithContext(ctx).Model(&store.PostEntity{}).
		Where("id = ?", postID).Update("metadata", raw).Error; err != nil {
		h.log.Warn("posts: saving link preview failed", "post", postID, "error", err)
	}
}

func (h *handler) siteURL() string {
	if h.core == nil || h.core.Config == nil {
		return ""
	}
	return h.core.Config.SiteUrl
}

func hasPreviewURL(embeds []map[string]any, rawURL string) bool {
	for _, embed := range embeds {
		kind, _ := embed["type"].(string)
		if kind != "link" {
			continue
		}
		value, _ := embed["url"].(string)
		if strings.EqualFold(value, rawURL) {
			return true
		}
	}
	return false
}
