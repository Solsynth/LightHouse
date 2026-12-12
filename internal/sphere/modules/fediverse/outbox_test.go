package fediverse

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

type queryRewriteTransport struct{ target *url.URL }

func (t queryRewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	rewritten := request.Clone(request.Context())
	rewritten.URL = &url.URL{
		Scheme:   t.target.Scheme,
		Host:     t.target.Host,
		Path:     request.URL.Path,
		RawQuery: request.URL.RawQuery,
	}
	return http.DefaultTransport.RoundTrip(rewritten)
}

func TestFetchRemoteOutboxPostsPaginatesAndFilters(t *testing.T) {
	withPublicResolver(t)
	srv, _ := newTestFediverseServer(t, "social.example.com")

	signedCount := 0
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Signature") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Request not signed"}`))
			return
		}
		signedCount++
		w.Header().Set("Content-Type", "application/activity+json")
		switch {
		case r.URL.Path == "/users/zenbrowser/outbox" && r.URL.RawQuery == "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "https://floss.social/users/zenbrowser/outbox",
				"type":       "OrderedCollection",
				"totalItems": 3,
				"first":      "https://floss.social/users/zenbrowser/outbox?page=true",
			})
		case r.URL.Path == "/users/zenbrowser/outbox" && r.URL.RawQuery == "page=true":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "https://floss.social/users/zenbrowser/outbox?page=true",
				"type":   "OrderedCollectionPage",
				"next":   "https://floss.social/users/zenbrowser/outbox?max_id=100&page=true",
				"partOf": "https://floss.social/users/zenbrowser/outbox",
				"orderedItems": []any{
					map[string]any{
						"id":        "https://floss.social/users/zenbrowser/statuses/101/activity",
						"type":      "Create",
						"published": "2026-12-10T10:00:00Z",
						"to":        []any{publicCollection},
						"object": map[string]any{
							"id":        "https://floss.social/users/zenbrowser/statuses/101",
							"type":      "Note",
							"published": "2026-12-10T10:00:00Z",
							"content":   "<p>Zen Browser 1.0</p>",
							"to":        []any{publicCollection},
						},
					},
					// Followers-only post must be filtered out.
					map[string]any{
						"id":        "https://floss.social/users/zenbrowser/statuses/100/activity",
						"type":      "Create",
						"published": "2026-12-09T10:00:00Z",
						"to":        []any{"https://floss.social/users/zenbrowser/followers"},
						"object": map[string]any{
							"id":        "https://floss.social/users/zenbrowser/statuses/100",
							"type":      "Note",
							"published": "2026-12-09T10:00:00Z",
							"content":   "<p>Private update</p>",
							"to":        []any{"https://floss.social/users/zenbrowser/followers"},
						},
					},
				},
			})
		case r.URL.Path == "/users/zenbrowser/outbox" && r.URL.RawQuery == "max_id=100&page=true":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "https://floss.social/users/zenbrowser/outbox?max_id=100&page=true",
				"type":   "OrderedCollectionPage",
				"partOf": "https://floss.social/users/zenbrowser/outbox",
				"orderedItems": []any{
					map[string]any{
						"id":        "https://floss.social/users/zenbrowser/statuses/99/activity",
						"type":      "Create",
						"published": "2026-12-08T10:00:00Z",
						"cc":        []any{publicCollection},
						"object": map[string]any{
							"id":        "https://floss.social/users/zenbrowser/statuses/99",
							"type":      "Note",
							"published": "2026-12-08T10:00:00Z",
							"content":   "<p>Earlier release</p>",
							"cc":        []any{publicCollection},
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer remote.Close()

	parsed, err := url.Parse(remote.URL)
	if err != nil {
		t.Fatalf("parse test server url: %v", err)
	}
	srv.http = &http.Client{Transport: queryRewriteTransport{target: parsed}}

	actorURI := "https://floss.social/users/zenbrowser"
	outboxURI := actorURI + "/outbox"
	actor := &store.PublisherEntity{
		ID:        uuid.New(),
		Name:      "zenbrowser@floss.social",
		Nick:      "Zen Browser",
		URI:       &actorURI,
		OutboxURI: &outboxURI,
	}
	publisher := store.PublisherToModel(actor)

	posts := srv.fetchRemoteOutboxPosts(context.Background(), actor, publisher, 20)
	if len(posts) != 2 {
		t.Fatalf("got %d posts, want 2 (101 and 99)", len(posts))
	}
	if deref(posts[0].FediverseURI) != "https://floss.social/users/zenbrowser/statuses/101" {
		t.Fatalf("first post URI = %q, want statuses/101", deref(posts[0].FediverseURI))
	}
	if deref(posts[1].FediverseURI) != "https://floss.social/users/zenbrowser/statuses/99" {
		t.Fatalf("second post URI = %q, want statuses/99", deref(posts[1].FediverseURI))
	}
	if signedCount != 3 {
		t.Fatalf("expected 3 signed outbox fetches, got %d", signedCount)
	}
}
