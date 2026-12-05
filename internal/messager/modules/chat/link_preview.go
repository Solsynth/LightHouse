package chat

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/linkpreview"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/internal/messager/model"
	"src.solsynth.dev/sosys/lighthouse/internal/messager/store"
)

// queueMessageLinkPreview expands the first links in a plain text message in
// the background, like DysonNetwork.Messager's ShouldQueueLinkPreview /
// CreateLinkPreviewBackgroundAsync pair.
func (i *instance) queueMessageLinkPreview(entity *store.ChatMessageEntity) {
	if entity == nil || i.sphere == nil || len(entity.EncryptionMeta) > 0 {
		return
	}
	if entity.Type != "text" || entity.Content == nil || strings.TrimSpace(*entity.Content) == "" {
		return
	}
	if len(linkpreview.ExtractURLs(*entity.Content, 1, i.siteURL())) == 0 {
		return
	}
	messageID := entity.ID
	go i.enrichMessageLinkPreviews(messageID)
}

// enrichMessageLinkPreviews fills meta.embeds on the message and delivers the
// `messages.sync.links` shadow row clients apply to the original message.
func (i *instance) enrichMessageLinkPreviews(messageID uuid.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var entity store.ChatMessageEntity
	if err := i.db.WithContext(ctx).Where("id = ?", messageID).First(&entity).Error; err != nil {
		return
	}
	if entity.Type != "text" || len(entity.EncryptionMeta) > 0 || entity.Content == nil {
		return
	}
	urls := linkpreview.ExtractURLs(*entity.Content, 3, i.siteURL())
	if len(urls) == 0 {
		return
	}

	meta := messageMeta(&entity)
	embeds := embedEntries(meta)
	added := false
	for _, rawURL := range urls {
		if hasPreviewEmbed(embeds, rawURL) {
			continue
		}
		preview, err := i.sphere.GetLinkPreview(ctx, rawURL)
		if err != nil {
			i.log.Debug("chat: link preview failed", "message", messageID, "url", rawURL, "error", err)
			continue
		}
		if preview == nil {
			continue
		}
		if hasPreviewEmbed(embeds, preview.GetUrl()) {
			continue
		}
		embeds = append(embeds, messageLinkEmbed(preview))
		added = true
	}
	if !added {
		return
	}

	meta["embeds"] = embeds
	if err := i.db.WithContext(ctx).Model(&store.ChatMessageEntity{}).
		Where("id = ?", messageID).Update("meta", store.ToJSON(meta)).Error; err != nil {
		i.log.Warn("chat: saving link preview failed", "message", messageID, "error", err)
		return
	}

	syncMeta := map[string]any{
		"message_id": entity.ID.String(),
		"embeds":     embeds,
	}
	syncEntity := &store.ChatMessageEntity{
		ID:               uuid.New(),
		Type:             "messages.sync.links",
		ChatRoomID:       entity.ChatRoomID,
		SenderID:         entity.SenderID,
		Meta:             store.ToJSON(syncMeta),
		Attachments:      store.ToJSON([]model.CloudFileReferenceObject{}),
		MembersMentioned: store.ToJSON([]string{}),
		ReactionsCount:   store.ToJSON(map[string]int{}),
	}
	if err := i.insertMessage(ctx, i.db, syncEntity); err != nil {
		i.log.Warn("chat: storing link preview sync failed", "message", messageID, "error", err)
		return
	}
	i.deliverMessage(ctx, &store.ChatRoomEntity{ID: entity.ChatRoomID}, nil, syncEntity, "messages.sync.links", false)
}

func messageLinkEmbed(preview *gen.DyLinkEmbed) map[string]any {
	embed := linkpreview.Preview{
		URL:         preview.GetUrl(),
		Title:       preview.GetTitle(),
		Description: preview.GetDescription(),
		ImageURL:    preview.GetImageUrl(),
		FaviconURL:  preview.GetFaviconUrl(),
		SiteName:    preview.GetSiteName(),
		ContentType: preview.GetContentType(),
		Author:      preview.GetAuthor(),
	}
	if published := preview.GetPublishedDate(); published != nil && published.IsValid() {
		value := published.AsTime()
		embed.PublishedDate = &value
	}
	return linkpreview.Embed(embed)
}

// embedEntries reads meta.embeds whether it came from JSON decoding ([]any) or
// was built in memory ([]map[string]any).
func embedEntries(meta map[string]any) []any {
	switch value := meta["embeds"].(type) {
	case []any:
		return value
	case []map[string]any:
		out := make([]any, 0, len(value))
		for _, item := range value {
			out = append(out, item)
		}
		return out
	default:
		return []any{}
	}
}

func hasPreviewEmbed(embeds []any, rawURL string) bool {
	if rawURL == "" {
		return false
	}
	for _, item := range embeds {
		embed, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if kind, _ := embed["type"].(string); kind != "link" {
			continue
		}
		if value, _ := embed["url"].(string); strings.EqualFold(value, rawURL) {
			return true
		}
	}
	return false
}

func (i *instance) siteURL() string {
	if i.host == nil || i.host.Core == nil || i.host.Core.Config == nil {
		return ""
	}
	return i.host.Core.Config.SiteUrl
}
