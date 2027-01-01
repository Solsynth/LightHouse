package core

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/mediaproxy"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/config"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/app"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// Services holds the Pulsar core dependency graph.
type Services struct {
	*app.Env
	Config     *config.Config
	Store      *store.Store
	MediaProxy *mediaproxy.Service
}

// RequirePermission gates a route on a fleet permission node.
//
// A Pulsar process without an authenticator is a standalone/test build (the
// app bootstrap always wires one when Stargate is configured), so the gate
// passes through there, matching the other services' "no permission provider"
// standalone mode. A configured authenticator with an unreachable permission
// service still fails closed inside authn.
func (s *Services) RequirePermission(key string) gin.HandlerFunc {
	if s == nil || s.Env == nil || s.Auth == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return s.Auth.RequirePermission(key)
}

// PublishSessionUpdate pushes live playback session changes to WebSocket
// clients via Blade. The actor receives the update for its own UI; friends
// need it too because their presence strips and toasts are invalidated by the
// same packet.
func (s *Services) PublishSessionUpdate(ctx context.Context, accountID uuid.UUID, session *model.ActiveSession) {
	if s.NATS == nil || !s.NATS.Enabled() {
		return
	}
	// Subscribers receive a copy with relay URLs: the caller keeps its
	// canonical object, and a later save cannot persist a signed URL. A nil
	// session is the "ended" signal and is published as-is.
	if session != nil {
		sessionCopy := *session
		model.ProxySession(&sessionCopy)
		session = &sessionCopy
	}
	payload := map[string]any{
		"account_id": accountID.String(),
		"session":    session,
	}
	if err := s.NATS.PublishWS(ctx, accountID.String(), "account.presence.activities.updated", payload); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to push session update via websocket", "account_id", accountID, "error", err)
		}
	}
	s.publishSessionToFriends(ctx, accountID, payload)
}

// friendsLookupTimeout bounds the cross-service social-graph read: a stalled
// Stargate must not pin a session publish or a friends-presence request.
const friendsLookupTimeout = 3 * time.Second

// ListFriendIDs resolves an account's friend ids from Stargate's social
// graph. Friends and close friends both come back (the friends-family list
// the fleet expects from ListFriends). A missing profile client or a failed
// call degrades to an empty list rather than failing the caller: the social
// graph is additive to presence, and a Pulsar deploy without Stargate
// configured simply has no friend-aware features.
func (s *Services) ListFriendIDs(ctx context.Context, accountID uuid.UUID) ([]uuid.UUID, error) {
	if s.Clients == nil || s.Clients.Profile == nil {
		return []uuid.UUID{}, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, friendsLookupTimeout)
	defer cancel()
	resp, err := s.Clients.Profile.ListFriends(callCtx, &gen.DyListRelationshipSimpleRequest{
		RelationIdentifier: &gen.DyListRelationshipSimpleRequest_AccountId{
			AccountId: accountID.String(),
		},
	})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(resp.GetAccountsId()))
	seen := make(map[uuid.UUID]struct{}, len(resp.GetAccountsId()))
	for _, raw := range resp.GetAccountsId() {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}

// publishSessionToFriends resolves the social graph in Stargate and fans the
// same packet out to each friend. Missing relationship RPCs only disable the
// realtime fan-out; the account's own push above still lands.
func (s *Services) publishSessionToFriends(ctx context.Context, accountID uuid.UUID, payload map[string]any) {
	if s.NATS == nil || !s.NATS.Enabled() {
		return
	}

	friendIDs, err := s.ListFriendIDs(ctx, accountID)
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to resolve friends for presence push", "account_id", accountID, "error", err)
		}
		return
	}
	if len(friendIDs) == 0 {
		return
	}
	friendIDStrings := make([]string, len(friendIDs))
	for i, id := range friendIDs {
		friendIDStrings[i] = id.String()
	}
	if err := s.NATS.PublishWSToAccounts(
		ctx,
		friendIDStrings,
		"account.presence.activities.updated",
		payload,
		"",
	); err != nil && s.Log != nil {
		s.Log.Warn("failed to push session update to friends", "account_id", accountID, "error", err)
	}
}

// PublishScrobbleCreated pushes one timeline event onto the fleet's
// timeline_events stream when a scrobble is written. The persisted account and
// feed timelines skip playback rows and read scrobble history from Pulsar
// directly; this event remains for realtime consumers. A disabled or absent
// NATS connection is a no-op.
func (s *Services) PublishScrobbleCreated(ctx context.Context, accountID uuid.UUID, scrobble *model.Scrobble) {
	if s.NATS == nil || !s.NATS.Enabled() {
		return
	}
	scrobbleCopy := *scrobble
	model.ProxyScrobble(&scrobbleCopy)
	scrobble = &scrobbleCopy
	if err := s.NATS.Bus.PublishTimeline(ctx, "pulsar", "scrobble.created", accountID.String(), scrobble.PlayedAt, scrobble); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to publish scrobble event", "scrobble_id", scrobble.ID, "error", err)
		}
	}
}

// reviewEventTypes maps a review mutation to its timeline event type; the
// delete action folds in as its own event so the timeline records the removal
// instead of silently keeping a review that no longer exists.
var reviewEventTypes = map[string]string{
	"created": "work.reviewed",
	"updated": "work.reviewed",
	"deleted": "work.review_deleted",
}

// WorkSnapshot carries lightweight catalog metadata embedded directly into
// timeline events (`work.reviewed`, `work.review_deleted`,
// `work.status_updated`, `work.favorite_added`, `work.favorite_removed`) so
// feed clients can render the work card immediately without an extra catalog
// lookup.
type WorkSnapshot struct {
	WorkTitle       string  `json:"work_title,omitempty"`
	WorkSubtitle    *string `json:"work_subtitle,omitempty"`
	WorkDomain      string  `json:"work_domain,omitempty"`
	WorkArtworkURL  *string `json:"work_artwork_url,omitempty"`
	WorkProvider    string  `json:"work_provider,omitempty"`
	WorkProviderKey string  `json:"work_provider_key,omitempty"`
}

func (s *Services) catalogWorkSnapshot(ctx context.Context, catalog *model.CatalogItem, catalogID *uuid.UUID) WorkSnapshot {
	if catalog == nil && catalogID != nil && *catalogID != uuid.Nil && s.Store != nil {
		if fetched, err := s.Store.GetCatalogItem(ctx, *catalogID); err == nil {
			catalog = fetched
		}
	}
	if catalog == nil {
		return WorkSnapshot{}
	}
	artwork := model.ProxyURL(catalog.ArtworkURL)
	if artwork == nil || *artwork == "" {
		artwork = model.ProxyURL(catalog.BannerURL)
	}
	return WorkSnapshot{
		WorkTitle:       catalog.Title,
		WorkSubtitle:    catalog.Subtitle,
		WorkDomain:      catalog.Domain,
		WorkArtworkURL:  artwork,
		WorkProvider:    catalog.Provider,
		WorkProviderKey: catalog.ProviderKey,
	}
}

// ReviewTimelineEvent embeds the persisted review alongside a snapshot of its
// catalog item for timeline consumers.
type ReviewTimelineEvent struct {
	*model.Review
	WorkSnapshot
}

// PublishReviewUpdated pushes a review create, update or delete onto the
// fleet's timeline_events stream so Stargate's account timeline can fold it
// in. A disabled or absent NATS connection is a no-op.
func (s *Services) PublishReviewUpdated(ctx context.Context, action string, review *model.Review) {
	if s.NATS == nil || !s.NATS.Enabled() || review == nil {
		return
	}
	eventType, ok := reviewEventTypes[action]
	if !ok {
		return
	}
	catalogID := review.CatalogID
	event := ReviewTimelineEvent{
		Review:       review,
		WorkSnapshot: s.catalogWorkSnapshot(ctx, nil, &catalogID),
	}
	if err := s.NATS.Bus.PublishTimeline(ctx, "pulsar", eventType, review.AccountID.String(), review.UpdatedAt, event); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to publish review event", "review_id", review.ID, "error", err)
		}
	}
}

// WorkStatusEvent is the timeline payload of one collection item status
// change (`plan_to_watch` → `watching`, …).
type WorkStatusEvent struct {
	CollectionID string  `json:"collection_id"`
	ItemID       string  `json:"item_id"`
	CatalogID    *string `json:"catalog_id,omitempty"`
	Status       string  `json:"status"`
	WorkSnapshot
}

// PublishWorkStatusUpdated emits the timeline event for a work status change
// so Stargate's account timeline and Sphere's explorable feed can fold it in.
// A disabled or absent NATS connection is a no-op.
func (s *Services) PublishWorkStatusUpdated(ctx context.Context, accountID uuid.UUID, item *model.CollectionItem) {
	if s.NATS == nil || !s.NATS.Enabled() || item == nil || item.Status == nil {
		return
	}
	event := WorkStatusEvent{
		CollectionID: item.CollectionID.String(),
		ItemID:       item.ID.String(),
		Status:       *item.Status,
		WorkSnapshot: s.catalogWorkSnapshot(ctx, item.CatalogItem, item.CatalogID),
	}
	if item.CatalogID != nil {
		catalogID := item.CatalogID.String()
		event.CatalogID = &catalogID
	}
	if err := s.NATS.Bus.PublishTimeline(ctx, "pulsar", "work.status_updated", accountID.String(), time.Now().UTC(), event); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to publish work status event", "item_id", item.ID, "error", err)
		}
	}
}

var favoriteEventTypes = map[string]string{
	"added":   "work.favorite_added",
	"removed": "work.favorite_removed",
}

// WorkFavoriteEvent is the timeline payload of adding or removing a work
// from an account's favourites collection.
type WorkFavoriteEvent struct {
	CollectionID string  `json:"collection_id"`
	ItemID       string  `json:"item_id,omitempty"`
	CatalogID    *string `json:"catalog_id,omitempty"`
	Kind         string  `json:"kind,omitempty"`
	WorkSnapshot
}

// PublishWorkFavoriteUpdated emits the timeline event when a work is added to
// or removed from an account's favourites collection. A disabled or absent NATS
// connection is a no-op.
func (s *Services) PublishWorkFavoriteUpdated(ctx context.Context, action string, accountID uuid.UUID, item *model.CollectionItem) {
	if s.NATS == nil || !s.NATS.Enabled() || item == nil {
		return
	}
	eventType, ok := favoriteEventTypes[action]
	if !ok {
		return
	}
	event := WorkFavoriteEvent{
		CollectionID: item.CollectionID.String(),
		Kind:         item.Kind,
		WorkSnapshot: s.catalogWorkSnapshot(ctx, item.CatalogItem, item.CatalogID),
	}
	if item.ID != uuid.Nil {
		event.ItemID = item.ID.String()
	}
	if item.CatalogID != nil {
		catalogID := item.CatalogID.String()
		event.CatalogID = &catalogID
	}
	if err := s.NATS.Bus.PublishTimeline(ctx, "pulsar", eventType, accountID.String(), time.Now().UTC(), event); err != nil {
		if s.Log != nil {
			s.Log.Warn("failed to publish work favorite event", "event_type", eventType, "item_id", item.ID, "error", err)
		}
	}
}

// ResolveAccount resolves an identifier (UUID or username) to an account UUID.
func (s *Services) ResolveAccount(ctx context.Context, identifier string) (uuid.UUID, error) {
	identifier = strings.TrimSpace(identifier)
	if id, err := uuid.Parse(identifier); err == nil {
		return id, nil
	}

	// Try lookup via Stargate Account gRPC service
	if s.Clients != nil && s.Clients.Account != nil {
		resp, err := s.Clients.Account.SearchAccount(ctx, &gen.DySearchAccountRequest{Query: identifier})
		if err == nil && resp != nil {
			for _, acc := range resp.GetAccounts() {
				if strings.EqualFold(acc.GetName(), identifier) || strings.EqualFold(acc.GetNick(), identifier) {
					if accID, err := uuid.Parse(acc.GetId()); err == nil {
						return accID, nil
					}
				}
			}
		}
	}

	return uuid.Nil, gormErrNotFound
}

type errNotFound string

func (e errNotFound) Error() string { return string(e) }

const gormErrNotFound = errNotFound("account not found")
