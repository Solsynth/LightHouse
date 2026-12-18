package timeline

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	timelinebus "src.solsynth.dev/sosys/lighthouse/shared/pkg/eventbus"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/eventbus"
)

// feedServiceEventTypes are the fleet timeline event types mixed into the
// explorable feed. Profile/name changes stay in the account timeline: they are
// not discovery material. Scrobbles are read from Pulsar's presence feed
// directly, so the consumer drops them instead of storing another copy.
var feedServiceEventTypes = []string{
	"realm.created",
	"realm.joined",
	"work.reviewed",
	"work.review_deleted",
	"work.status_updated",
	"work.favorite_added",
	"work.favorite_removed",
}

// isFeedServiceEvent reports whether the feed can render the event type. The
// consumer drops everything else at ingest, so high-volume playback events
// never occupy a timeline_service_events row.
func isFeedServiceEvent(eventType string) bool {
	return slices.Contains(feedServiceEventTypes, eventType)
}

const (
	// serviceEventMaxBundled caps the number of sub-events embedded inside a
	// single bundled row's `bundled_events` array so payloads stay compact.
	serviceEventMaxBundled = 10

	// serviceEventCandidateMultiplier over-fetches raw rows before coalescing
	// so one user's burst does not hide other users' events behind it.
	serviceEventCandidateMultiplier = 4
	serviceEventMaxCandidates       = 100
)

// maxServiceEventsForPage caps how many service event rows can be mixed into a
// single feed page so they never starve posts or trigger empty-post retries.
func maxServiceEventsForPage(take int) int {
	if take <= 0 {
		return 0
	}
	return max(1, take/4)
}

// allowedFeedServiceEventTypes returns feedServiceEventTypes minus any types
// excluded by the client. If "service.event" itself is excluded, it returns
// nil so the database query can be skipped completely.
func allowedFeedServiceEventTypes(excludeEvents map[string]struct{}) []string {
	if len(excludeEvents) == 0 {
		return feedServiceEventTypes
	}
	if _, allExcluded := excludeEvents["service.event"]; allExcluded {
		return nil
	}
	allowed := make([]string, 0, len(feedServiceEventTypes))
	for _, t := range feedServiceEventTypes {
		if _, excluded := excludeEvents[t]; !excluded {
			allowed = append(allowed, t)
		}
	}
	return allowed
}

// parseExcludedEventTypes parses repeated or comma-separated `exclude_events`
// query values into a normalized lookup set.
func parseExcludedEventTypes(rawValues []string) map[string]struct{} {
	if len(rawValues) == 0 {
		return nil
	}
	out := make(map[string]struct{})
	for _, raw := range rawValues {
		for _, part := range strings.Split(raw, ",") {
			if token := strings.ToLower(strings.TrimSpace(part)); token != "" {
				out[token] = struct{}{}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// serviceFeedEvents loads the folded timeline events that belong in one feed
// page, rendered as `service.event` rows. Repeated events of the same domain
// group (e.g. work reviews + work status updates) by the same account in a
// page are coalesced into one bundled row regardless of timestamp, and total
// rows are capped per page so service events never drown out posts.
// It never fails the feed: a database error logs and yields no rows.
func (s *service) serviceFeedEvents(
	ctx context.Context,
	cursor *time.Time,
	take int,
	excludeAccounts map[uuid.UUID]struct{},
	excludeEvents map[string]struct{},
) []model.TimelineEvent {
	if s.events == nil || take <= 0 {
		return nil
	}
	eventTypes := allowedFeedServiceEventTypes(excludeEvents)
	if len(eventTypes) == 0 {
		return nil
	}
	candidateLimit := min(max(take*serviceEventCandidateMultiplier, take), serviceEventMaxCandidates)
	events, err := s.events.ListTimelineServiceEventsBefore(ctx, eventTypes, cursor, candidateLimit)
	if err != nil {
		s.log.Warn("timeline: read service events", "error", err)
		return nil
	}
	return coalesceServiceEvents(events, excludeAccounts, maxServiceEventsForPage(take))
}

type serviceEventGroup struct {
	groupKey    string
	lead        store.TimelineServiceEvent
	totalCount  int
	bundled     []store.TimelineServiceEvent
	seenTargets map[string]int // targetKey -> index in bundled (-1 if overflowed)
}

// serviceEventGroupKey maps related event types to a shared grouping bucket so
// interleaved updates by the same user (such as reviewing a work and updating
// its watch/play status) fold into one card instead of alternating rows.
func serviceEventGroupKey(eventType string) string {
	switch eventType {
	case "work.reviewed", "work.review_deleted", "work.status_updated", "work.favorite_added", "work.favorite_removed":
		return "work"
	case "realm.created", "realm.joined":
		return "realm"
	default:
		return eventType
	}
}

// coalesceServiceEvents folds newest-first service events from the same
// (account, event_group) into a single `service.event` row regardless of time
// gap, deduplicating repeated updates to the same target (e.g. same work or
// realm), skipping excluded accounts, and capping the number of emitted rows
// to maxEvents.
func coalesceServiceEvents(
	events []store.TimelineServiceEvent,
	excludeAccounts map[uuid.UUID]struct{},
	maxEvents int,
) []model.TimelineEvent {
	if len(events) == 0 || maxEvents == 0 {
		return nil
	}

	groups := make([]*serviceEventGroup, 0, min(len(events), maxEvents))
	byKey := make(map[string]*serviceEventGroup, min(len(events), maxEvents))

	for i := range events {
		event := events[i]
		if _, excluded := excludeAccounts[event.AccountID]; excluded {
			continue
		}
		groupKey := event.AccountID.String() + ":" + serviceEventGroupKey(event.EventType)
		targetKey := serviceEventTargetKey(event.EventType, event.Payload)

		if targetGroup, exists := byKey[groupKey]; exists {
			if targetKey != "" {
				if existingIdx, dup := targetGroup.seenTargets[targetKey]; dup {
					// If the existing entry for this work is only a status update
					// and this event is a richer review for the same work,
					// upgrade it in place so the rating/review text stays visible.
					if existingIdx >= 0 && existingIdx < len(targetGroup.bundled) &&
						targetGroup.bundled[existingIdx].EventType == "work.status_updated" &&
						event.EventType == "work.reviewed" {
						targetGroup.bundled[existingIdx] = event
						if existingIdx == 0 {
							targetGroup.lead = event
						}
					}
					continue
				}
			}
			targetGroup.totalCount++
			if len(targetGroup.bundled) < serviceEventMaxBundled {
				idx := len(targetGroup.bundled)
				targetGroup.bundled = append(targetGroup.bundled, event)
				if targetKey != "" {
					targetGroup.seenTargets[targetKey] = idx
				}
			} else if targetKey != "" {
				targetGroup.seenTargets[targetKey] = -1
			}
			continue
		}

		if maxEvents > 0 && len(groups) >= maxEvents {
			// Keep scanning remaining candidates so older events belonging to
			// already-selected groups still fold into their bundle counts.
			continue
		}

		seen := make(map[string]int)
		if targetKey != "" {
			seen[targetKey] = 0
		}
		g := &serviceEventGroup{
			groupKey:    groupKey,
			lead:        event,
			totalCount:  1,
			bundled:     []store.TimelineServiceEvent{event},
			seenTargets: seen,
		}
		groups = append(groups, g)
		byKey[groupKey] = g
	}

	out := make([]model.TimelineEvent, 0, len(groups))
	for _, g := range groups {
		lead := g.lead
		created := model.Time(lead.OccurredAt.UTC())
		// Everything a client needs travels in `data`: the frozen SDK
		// models (Solian) carry no `meta` field. Top-level fields always
		// mirror the lead event so older clients render cleanly.
		data := map[string]any{
			"source":     lead.Source,
			"event_type": lead.EventType,
			"account_id": lead.AccountID.String(),
			"payload":    json.RawMessage(lead.Payload),
		}
		if g.totalCount > 1 {
			bundled := make([]map[string]any, 0, len(g.bundled))
			for _, item := range g.bundled {
				bundled = append(bundled, map[string]any{
					"id":          item.ID.String(),
					"source":      item.Source,
					"event_type":  item.EventType,
					"occurred_at": item.OccurredAt.UTC().Format(time.RFC3339Nano),
					"payload":     json.RawMessage(item.Payload),
				})
			}
			data["bundled_count"] = g.totalCount
			data["bundled_events"] = bundled
		}
		out = append(out, model.TimelineEvent{
			ID:                 lead.ID.String(),
			Type:               "service.event",
			ResourceIdentifier: lead.ID.String(),
			Data:               data,
			CreatedAt:          &created,
			UpdatedAt:          &created,
		})
	}
	return out
}

// serviceEventTargetKey extracts the resource identifier inside an event's
// payload (work catalog_id or realm slug) so repeated updates to the exact
// same item within a burst collapse to one entry.
func serviceEventTargetKey(eventType string, raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	switch eventType {
	case "work.reviewed", "work.review_deleted", "work.status_updated", "work.favorite_added", "work.favorite_removed":
		if id, ok := payload["catalog_id"].(string); ok {
			return id
		}
	case "realm.created", "realm.joined":
		if slug, ok := payload["slug"].(string); ok {
			return slug
		}
	}
	return ""
}

// consumeTimelineEvents folds the fleet `timeline_events` stream into this
// service's own timeline_service_events table so the feed can join it without
// a cross-service read. It runs until ctx is cancelled.
func (s *service) consumeTimelineEvents(ctx context.Context, bus *eventbus.Client) {
	if bus == nil || !bus.Enabled() || s.events == nil {
		return
	}
	err := bus.Consume(ctx, timelinebus.TimelineStream, timelinebus.TimelineSubjectPrefix+">", "sphere_timeline_events", func(raw []byte) error {
		parsed, ok := timelinebus.ParseTimelineEvent(raw)
		if !ok {
			return nil
		}
		if !isFeedServiceEvent(parsed.EventType) {
			return nil
		}
		accountID, err := uuid.Parse(parsed.AccountID)
		if err != nil {
			return nil
		}
		if _, err := s.events.InsertTimelineServiceEvent(ctx, store.TimelineServiceEvent{
			AccountID:  accountID,
			EventType:  parsed.EventType,
			Source:     parsed.Service,
			SourceID:   parsed.EventID,
			OccurredAt: parsed.OccurredAt,
			Payload:    parsed.Data,
		}); err != nil {
			s.log.Warn("timeline: store service event", "event_id", parsed.EventID, "error", err)
			return err
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		s.log.Warn("timeline: service event consumer stopped", "error", err)
	}
}
