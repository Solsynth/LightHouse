package timeline

import "testing"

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
		{"realm.created", true},
		{"realm.joined", true},
	} {
		if got := isFeedServiceEvent(tc.eventType); got != tc.want {
			t.Errorf("isFeedServiceEvent(%q) = %v, want %v", tc.eventType, got, tc.want)
		}
	}
}
