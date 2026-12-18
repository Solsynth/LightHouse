package timeline

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

// TestIsFeedServiceEvent pins the ingest allowlist: the consumer only stores
// event types the explorable feed can render, so playback history and other
// high-volume timeline traffic never reaches timeline_service_events.
func TestIsFeedServiceEvent(t *testing.T) {
	for _, tc := range []struct {
		eventType string
		want      bool
	}{
		{"scrobble.created", false},
		{"profile.updated", false},
		{"name.changed", false},
		{"work.reviewed", true},
		{"work.review_deleted", true},
		{"work.status_updated", true},
		{"work.favorite_added", true},
		{"work.favorite_removed", true},
		{"realm.created", true},
		{"realm.joined", true},
	} {
		if got := isFeedServiceEvent(tc.eventType); got != tc.want {
			t.Errorf("isFeedServiceEvent(%q) = %v, want %v", tc.eventType, got, tc.want)
		}
	}
}

func TestCoalesceServiceEventsGroupsWithoutTimeWindow(t *testing.T) {
	alice := uuid.New()
	bob := uuid.New()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	makeEvent := func(account uuid.UUID, eventType string, offset time.Duration, catalogID string) store.TimelineServiceEvent {
		raw, _ := json.Marshal(map[string]any{"catalog_id": catalogID})
		return store.TimelineServiceEvent{
			ID:         uuid.New(),
			AccountID:  account,
			EventType:  eventType,
			Source:     "pulsar",
			OccurredAt: now.Add(-offset),
			Payload:    raw,
		}
	}

	events := []store.TimelineServiceEvent{
		// Alice's work status update and review for the same work (ghostrunner)
		// should fold into one entry, upgrading to work.reviewed.
		makeEvent(alice, "work.status_updated", 0, "work-1"),
		makeEvent(alice, "work.reviewed", 1*time.Minute, "work-1"),
		// Another work reviewed by Alice 12 hours earlier still groups into
		// Alice's work bundle (no time cutoff).
		makeEvent(alice, "work.reviewed", 12*time.Hour, "work-2"),
		// Different user stays separate.
		makeEvent(bob, "work.status_updated", 13*time.Hour, "work-9"),
		// Different domain group (realm vs work) for Alice stays separate.
		makeEvent(alice, "realm.joined", 14*time.Hour, ""),
	}

	got := coalesceServiceEvents(events, nil, 5)
	if len(got) != 3 {
		t.Fatalf("got %d coalesced events, want 3", len(got))
	}

	firstData, ok := got[0].Data.(map[string]any)
	if !ok {
		t.Fatalf("first event data has unexpected type %T", got[0].Data)
	}
	if firstData["event_type"] != "work.reviewed" {
		t.Errorf("first event_type = %v, want work.reviewed", firstData["event_type"])
	}
	if firstData["bundled_count"] != 2 {
		t.Errorf("first event bundled_count = %v, want 2", firstData["bundled_count"])
	}
	bundled, ok := firstData["bundled_events"].([]map[string]any)
	if !ok || len(bundled) != 2 {
		t.Fatalf("first event bundled_events len = %d, want 2", len(bundled))
	}

	// Bob's single event has no bundled_count key.
	secondData := got[1].Data.(map[string]any)
	if _, exists := secondData["bundled_count"]; exists {
		t.Errorf("single event should not set bundled_count, got %v", secondData["bundled_count"])
	}
	if secondData["account_id"] != bob.String() {
		t.Errorf("second event account_id = %v, want %v", secondData["account_id"], bob)
	}

	// Alice's realm event stays in its own group.
	thirdData := got[2].Data.(map[string]any)
	if thirdData["event_type"] != "realm.joined" {
		t.Errorf("third event_type = %v, want realm.joined", thirdData["event_type"])
	}
}

func TestCoalesceServiceEventsRespectsCapAndExclusions(t *testing.T) {
	blocked := uuid.New()
	u1, u2, u3 := uuid.New(), uuid.New(), uuid.New()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	makeEvent := func(account uuid.UUID, offset time.Duration, catalogID string) store.TimelineServiceEvent {
		raw, _ := json.Marshal(map[string]any{"catalog_id": catalogID})
		return store.TimelineServiceEvent{
			ID:         uuid.New(),
			AccountID:  account,
			EventType:  "work.reviewed",
			Source:     "pulsar",
			OccurredAt: now.Add(-offset),
			Payload:    raw,
		}
	}

	events := []store.TimelineServiceEvent{
		makeEvent(blocked, 0, "work-b"),
		makeEvent(u1, 1*time.Minute, "work-1a"),
		makeEvent(u2, 2*time.Minute, "work-2a"),
		makeEvent(u3, 3*time.Minute, "work-3a"),
		// Older event for u1 still folds into u1's already-selected group even
		// after the cap of 2 rows has been reached.
		makeEvent(u1, 24*time.Hour, "work-1b"),
	}

	exclude := map[uuid.UUID]struct{}{blocked: {}}
	got := coalesceServiceEvents(events, exclude, 2)
	if len(got) != 2 {
		t.Fatalf("got %d events, want 2", len(got))
	}
	firstData := got[0].Data.(map[string]any)
	if firstData["account_id"] != u1.String() {
		t.Errorf("first event account_id = %v, want %v", firstData["account_id"], u1)
	}
	if firstData["bundled_count"] != 2 {
		t.Errorf("first event bundled_count = %v, want 2", firstData["bundled_count"])
	}
}

func TestExcludedEventTypesParsingAndFiltering(t *testing.T) {
	excluded := parseExcludedEventTypes([]string{"work.reviewed, work.status_updated", "presence.friend"})
	if len(excluded) != 3 {
		t.Fatalf("got %d excluded types, want 3", len(excluded))
	}
	allowed := allowedFeedServiceEventTypes(excluded)
	for _, item := range allowed {
		if item == "work.reviewed" || item == "work.status_updated" {
			t.Errorf("unexpected excluded type %q in allowed list", item)
		}
	}
	wantAllowed := len(feedServiceEventTypes) - 2
	if len(allowed) != wantAllowed {
		t.Errorf("got %d allowed types, want %d (%v)", len(allowed), wantAllowed, allowed)
	}

	allOff := parseExcludedEventTypes([]string{"service.event"})
	if got := allowedFeedServiceEventTypes(allOff); len(got) != 0 {
		t.Errorf("expected empty allowed list when service.event is excluded, got %v", got)
	}
}
