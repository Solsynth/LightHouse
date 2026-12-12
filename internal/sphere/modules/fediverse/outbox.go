package fediverse

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

const (
	maxOutboxPages   = 5
	outboxFetchLimit = 10 * time.Second
	outboxCacheTTL   = 2 * time.Minute
)

type cachedOutbox struct {
	Posts     []model.Post `json:"posts"`
	Exhausted bool         `json:"exhausted"`
}

// fetchRemoteOutboxPosts fetches public posts from a remote actor's ActivityPub
// outbox collection (following OrderedCollection -> first -> next pages) up to
// minCount items, with a short Redis cache when Redis is available.
func (s *server) fetchRemoteOutboxPosts(ctx context.Context, actor *store.PublisherEntity, publisher model.Publisher, minCount int) []model.Post {
	if actor == nil || actor.URI == nil || *actor.URI == "" {
		return nil
	}
	if strings.EqualFold(hostOfURL(*actor.URI), s.domain) {
		return nil
	}
	if minCount <= 0 {
		minCount = 20
	}

	cacheKey := "activitypub:outbox:" + actor.ID.String()
	if s.core != nil && s.core.Redis != nil {
		var cached cachedOutbox
		if found, err := s.core.Redis.Get(ctx, cacheKey, &cached); err == nil && found {
			if cached.Exhausted || len(cached.Posts) >= minCount {
				return cached.Posts
			}
		}
	}

	fetchCtx, cancel := context.WithTimeout(ctx, outboxFetchLimit)
	defer cancel()

	outboxURI := deref(actor.OutboxURI)
	if outboxURI == "" {
		if err := s.discovery.fetchActorData(fetchCtx, actor); err != nil {
			s.log.Warn("failed to refresh actor for outbox URI", "actor", *actor.URI, "error", err)
			return nil
		}
		outboxURI = deref(actor.OutboxURI)
		if outboxURI == "" {
			return nil
		}
	}

	root, err := s.discovery.fetchDocument(fetchCtx, outboxURI, nil)
	if err != nil {
		s.log.Warn("failed to fetch remote actor outbox", "actor", *actor.URI, "outbox", outboxURI, "error", err)
		return nil
	}

	posts := make([]model.Post, 0, minCount)
	seenObjects := make(map[string]struct{}, minCount)
	visitedPages := map[string]bool{outboxURI: true}

	appendItems := func(doc map[string]any) {
		rawItems := getObjects(doc, "orderedItems")
		if len(rawItems) == 0 {
			rawItems = getObjects(doc, "items")
		}
		for _, raw := range rawItems {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			post, objectID, ok := outboxItemToPost(entry, actor, publisher)
			if !ok || objectID == "" {
				continue
			}
			if _, dup := seenObjects[objectID]; dup {
				continue
			}
			seenObjects[objectID] = struct{}{}
			posts = append(posts, post)
		}
	}

	appendItems(root)

	exhausted := false
	nextPage, nextURL := extractPageRef(root, "first")
	if nextPage == nil && nextURL == "" {
		exhausted = true
	}

	for pageCount := 0; pageCount < maxOutboxPages && len(posts) < minCount; pageCount++ {
		var page map[string]any
		switch {
		case nextPage != nil:
			page = nextPage
			if pageID := getString(page, "id"); pageID != "" {
				visitedPages[pageID] = true
			}
		case nextURL != "":
			if visitedPages[nextURL] {
				exhausted = true
				break
			}
			visitedPages[nextURL] = true
			fetched, fetchErr := s.discovery.fetchDocument(fetchCtx, nextURL, nil)
			if fetchErr != nil {
				s.log.Warn("failed to fetch remote outbox page", "actor", *actor.URI, "page", nextURL, "error", fetchErr)
				break
			}
			page = fetched
		default:
			exhausted = true
		}
		if page == nil {
			break
		}

		before := len(posts)
		appendItems(page)

		nextPage, nextURL = extractPageRef(page, "next")
		if nextPage == nil && nextURL == "" {
			exhausted = true
			break
		}
		// Guard against servers that keep returning empty next pages.
		if len(posts) == before && len(getObjects(page, "orderedItems")) == 0 && len(getObjects(page, "items")) == 0 {
			exhausted = true
			break
		}
	}

	if s.core != nil && s.core.Redis != nil && (len(posts) > 0 || exhausted) {
		_ = s.core.Redis.Set(ctx, cacheKey, cachedOutbox{
			Posts:     posts,
			Exhausted: exhausted,
		}, outboxCacheTTL)
	}
	return posts
}

// extractPageRef handles ActivityPub "first"/"next" links, which may be either
// a URL string or an embedded CollectionPage object.
func extractPageRef(doc map[string]any, field string) (map[string]any, string) {
	raw, ok := doc[field]
	if !ok || raw == nil {
		return nil, ""
	}
	switch typed := raw.(type) {
	case string:
		return nil, strings.TrimSpace(typed)
	case map[string]any:
		if len(getObjects(typed, "orderedItems")) > 0 || len(getObjects(typed, "items")) > 0 {
			return typed, ""
		}
		if id := getString(typed, "id"); id != "" {
			return nil, id
		}
		return typed, ""
	default:
		return nil, ""
	}
}

func outboxItemToPost(item map[string]any, actor *store.PublisherEntity, publisher model.Publisher) (model.Post, string, bool) {
	itemType := getString(item, "type")
	activityPublished := parseInstant(item["published"])

	var object map[string]any
	switch itemType {
	case "Create":
		object = getObject(item, "object")
		if object == nil {
			return model.Post{}, "", false
		}
		if !isPublicActivity(item) && !isPublicActivity(object) {
			return model.Post{}, "", false
		}
	case "Announce":
		object = getObject(item, "object")
		if object == nil {
			return model.Post{}, "", false
		}
		if !isPublicActivity(item) && !isPublicActivity(object) {
			return model.Post{}, "", false
		}
	case "Note", "Article":
		object = item
		if !isPublicActivity(object) {
			return model.Post{}, "", false
		}
	default:
		return model.Post{}, "", false
	}

	objectType := getString(object, "type")
	if objectType != "Note" && objectType != "Article" {
		return model.Post{}, "", false
	}
	objectID := getString(object, "id")
	if objectID == "" {
		return model.Post{}, "", false
	}

	published := parseInstant(object["published"])
	if published == nil {
		published = activityPublished
	}
	now := time.Now().UTC()
	createdAt := now
	if published != nil {
		createdAt = *published
	}

	entity := store.PostEntity{
		ID:           uuid.NewSHA1(uuid.NameSpaceURL, []byte(objectID)),
		EntityBase:   store.EntityBase{CreatedAt: createdAt, UpdatedAt: createdAt},
		FediverseURI: &objectID,
		PublisherID:  actor.ID,
		Visibility:   int(model.VisibilityPublic),
		ContentType:  int(model.ContentTypeHTML),
		PublishedAt:  published,
	}
	if objectType == "Article" {
		ft := 2
		entity.FediverseType = &ft
		entity.Type = int(model.PostTypeArticle)
	} else {
		ft := 1
		entity.FediverseType = &ft
		entity.Type = int(model.PostTypeMoment)
	}
	if name := getString(object, "name"); name != "" {
		entity.Title = &name
	}
	if summary := getString(object, "summary"); summary != "" {
		entity.Description = &summary
	}
	if content := getString(object, "content"); content != "" {
		entity.Content = &content
	}
	if language := getString(object, "language"); language != "" {
		entity.Language = &language
	} else if contentMap := getObject(object, "contentMap"); len(contentMap) > 0 {
		for lang := range contentMap {
			if lang != "" {
				l := lang
				entity.Language = &l
				break
			}
		}
	}
	if updated := parseInstant(object["updated"]); updated != nil {
		entity.EditedAt = updated
	}
	if attachments := convertAttachments(object["attachment"]); len(attachments) > 0 {
		entity.Attachments = store.ToJSON(attachments)
	}

	post := store.PostToModel(&entity)
	post.Publisher = &publisher
	return post, objectID, true
}

func isPublicActivity(doc map[string]any) bool {
	hasAudience := false
	for _, field := range []string{"to", "cc"} {
		raw, ok := doc[field]
		if !ok || raw == nil {
			continue
		}
		hasAudience = true
		switch typed := raw.(type) {
		case string:
			if isPublicTarget(typed) {
				return true
			}
		case []any:
			for _, item := range typed {
				if isPublicTarget(anyToString(item)) {
					return true
				}
			}
		}
	}
	// If neither to nor cc is specified on an outbox item, treat it as public.
	return !hasAudience
}

func isPublicTarget(uri string) bool {
	switch strings.TrimSpace(uri) {
	case publicCollection, "as:Public", "Public":
		return true
	default:
		return false
	}
}

func sortPostsByTimeDesc(items []model.Post) {
	sort.SliceStable(items, func(i, j int) bool {
		return postSortTime(items[i]).After(postSortTime(items[j]))
	})
}

func postSortTime(p model.Post) time.Time {
	if p.PublishedAt != nil {
		return p.PublishedAt.Time()
	}
	return p.CreatedAt.Time()
}
