package metadata

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newSteamTestServer(t *testing.T, appID int, appType, name string, developers, publishers []string) *httptest.Server {
	t.Helper()
	quoted := func(values []string) string {
		parts := make([]string, 0, len(values))
		for _, value := range values {
			parts = append(parts, fmt.Sprintf("%q", value))
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	body := fmt.Sprintf(`{"%d":{"success":true,"data":{"type":%q,"name":%q,"steam_appid":%d,"developers":%s,"publishers":%s,"release_date":{"coming_soon":false,"date":"1 Jan, 2020"},"genres":[]}}}`,
		appID, appType, name, appID, quoted(developers), quoted(publishers))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/appdetails" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestSteamProviderUsesDeveloperAsSubtitle(t *testing.T) {
	server := newSteamTestServer(t, 730, "game", "Counter-Strike 2", []string{"Valve"}, nil)
	provider := NewSteamProvider(server.URL, "")

	media, err := provider.FetchByProviderKey(context.Background(), "730")
	if err != nil {
		t.Fatalf("fetch game: %v", err)
	}
	if media.Subtitle != "Valve" {
		t.Fatalf("subtitle = %q, want the developer", media.Subtitle)
	}
	if len(media.Creators) != 1 || media.Creators[0].Name != "Valve" {
		t.Fatalf("creators = %+v, want Valve", media.Creators)
	}
}

func TestSteamProviderFallsBackToSteamSubtitle(t *testing.T) {
	server := newSteamTestServer(t, 730, "game", "Counter-Strike 2", nil, nil)
	provider := NewSteamProvider(server.URL, "")

	media, err := provider.FetchByProviderKey(context.Background(), "730")
	if err != nil {
		t.Fatalf("fetch game: %v", err)
	}
	if media.Subtitle != "Steam" {
		t.Fatalf("subtitle = %q, want Steam", media.Subtitle)
	}
}

func TestSteamProviderSkipsNonGameApps(t *testing.T) {
	server := newSteamTestServer(t, 9000, "software", "Not A Game", []string{"Some Vendor"}, nil)
	provider := NewSteamProvider(server.URL, "")

	_, err := provider.FetchByProviderKey(context.Background(), "9000")
	if err == nil {
		t.Fatal("expected a non-game app to be skipped")
	}
	if !strings.Contains(err.Error(), "not a game") {
		t.Fatalf("unexpected error: %v", err)
	}
}
