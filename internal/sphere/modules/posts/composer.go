package posts

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

// composerPort exposes automated post creation to sibling modules. It runs
// the same publish pipeline as the HTTP handler minus the request wiring:
// side effects, search index and federation all dispatch.
type composerPort struct{ h *handler }

// CreateLinkPost publishes a public blog link post. A post for the same
// publisher and link already existing is not an error: it reports created
// false so callers can treat repeats as a no-op.
func (p *composerPort) CreateLinkPost(ctx context.Context, publisherID uuid.UUID, link, title, description, source string) (bool, error) {
	h := p.h
	if link == "" || publisherID == uuid.Nil {
		return false, errors.New("link post requires a publisher and a link")
	}

	var existing int64
	if err := h.db.WithContext(ctx).Model(&store.PostEntity{}).
		Where("publisher_id = ? AND type = ? AND content = ?", publisherID, int(model.PostTypeBlog), link).
		Count(&existing).Error; err != nil {
		return false, err
	}
	if existing > 0 {
		return false, nil
	}

	now := time.Now().UTC()
	var descriptionPtr *string
	if description != "" {
		descriptionPtr = &description
	}
	ent := store.PostEntity{
		ID:                uuid.New(),
		Title:             &title,
		Description:       descriptionPtr,
		Content:           &link,
		Visibility:        int(model.VisibilityPublic),
		ContentType:       int(model.ContentTypeMarkdown),
		Type:              int(model.PostTypeBlog),
		PublisherID:       publisherID,
		Metadata:          store.ToJSON(map[string]any{"source": source}),
		Mentions:          store.ToJSON([]model.ContentMention{}),
		Attachments:       store.ToJSON([]model.CloudFileReferenceObject{}),
		PublishedAt:       &now,
		PublishNotifiedAt: &now,
	}
	if err := h.db.WithContext(ctx).Create(&ent).Error; err != nil {
		return false, err
	}

	h.enqueueClassification(ent.ID)
	h.enqueueSignals(ent.ID)
	if err := h.writePostIndex(ctx, &ent); err != nil {
		h.log.Warn("posts: index composed post failed", "post", ent.ID, "error", err)
	}
	h.dispatchPostEvent(ctx, &ent, nil, "created", uuid.Nil)
	return true, nil
}
