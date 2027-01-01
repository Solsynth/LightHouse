package metadata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

func TestNeoDBSearchSkipsManga(t *testing.T) {
	var gotAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/catalog/search" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if got := r.URL.Query().Get("category"); got != "book" {
			t.Errorf("expected book category, got %q", got)
		}
		if got := r.URL.Query().Get("query"); got != "活着" {
			t.Errorf("expected the Chinese query, got %q", got)
		}
		gotAgent = r.Header.Get("User-Agent")

		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"data": [
				{
					"uuid": "live001",
					"type": "Edition",
					"category": "book",
					"display_title": "活着",
					"title": "活着",
					"description": "<p>福贵的一生。</p>",
					"cover_image_url": "https://neodb.social/m/book/live.jpg",
					"credits": [
						{"role": "author", "name": "余华"},
						{"role": "publisher", "name": "作家出版社"}
					],
					"tags": ["2012", "1文学", "2中国当代文学", "3小说", "i 文学", "余华", "活着", "c_小说", "n_中国", "文学", "a_余华", "p_作家出版社"],
					"pub_house": "作家出版社",
					"pub_year": 2012,
					"pub_month": 8,
					"pages": 191,
					"isbn": "9787506365437",
					"external_resources": [
						{"url": "https://book.douban.com/subject/4913064/"},
						{"url": "https://www.goodreads.com/book/show/25731797"}
					]
				},
				{
					"uuid": "manga001",
					"type": "Edition",
					"category": "book",
					"display_title": "鬼灭之刃 1",
					"title": "鬼灭之刃 1",
					"tags": ["漫画", "manga", "jump"]
				}
			],
			"count": 2,
			"pages": 1
		}`)
	}))
	defer srv.Close()

	provider := NewNeoDBProvider(srv.URL, "Pulsar-Test/1.0")
	results, err := provider.Search(context.Background(), " 活着 ", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotAgent != "Pulsar-Test/1.0" {
		t.Errorf("expected configured user agent, got %q", gotAgent)
	}
	if len(results) != 1 {
		t.Fatalf("expected the manga row to be dropped, got %+v", results)
	}

	got := results[0]
	if got.Domain != model.DomainLiterature {
		t.Errorf("expected literature domain, got %q", got.Domain)
	}
	if got.URN != "pulsar:literature:neodb:live001" || got.Slug != "neodb-live001" {
		t.Errorf("unexpected identifiers: urn=%q slug=%q", got.URN, got.Slug)
	}
	if got.Title != "活着" || got.Subtitle != "余华" {
		t.Errorf("unexpected title/subtitle: %q / %q", got.Title, got.Subtitle)
	}
	if got.Caption != "作家出版社 · 2012 · 191 pages" {
		t.Errorf("unexpected caption: %q", got.Caption)
	}
	if got.Description != "福贵的一生。" {
		t.Errorf("expected HTML to be stripped, got %q", got.Description)
	}
	if got.ReleaseDate != "2012-08" {
		t.Errorf("unexpected release date: %q", got.ReleaseDate)
	}
	if got.ArtworkURL != "https://neodb.social/m/book/live.jpg" {
		t.Errorf("unexpected artwork: %q", got.ArtworkURL)
	}
	for _, genre := range []string{"小说", "中国", "文学"} {
		if !containsString(got.Genres, genre) {
			t.Errorf("expected genre %q in %+v", genre, got.Genres)
		}
	}
	for _, noise := range []string{"2012", "1文学", "2中国当代文学", "3小说", "i 文学", "余华", "活着", "a_余华", "p_作家出版社"} {
		if containsString(got.Genres, noise) {
			t.Errorf("expected %q to be filtered out of %+v", noise, got.Genres)
		}
	}
	if got.ExternalIDs["neodb"] != "live001" || got.ExternalIDs["isbn"] != "9787506365437" {
		t.Errorf("unexpected external ids: %+v", got.ExternalIDs)
	}
	if got.ExternalIDs["douban"] != "4913064" || got.ExternalIDs["goodreads"] != "25731797" {
		t.Errorf("expected source ids, got %+v", got.ExternalIDs)
	}
	if !hasExternalLink(got.ExternalLinks, "douban", "Douban") ||
		!hasExternalLink(got.ExternalLinks, "goodreads", "Goodreads") {
		t.Errorf("expected Douban and Goodreads links, got %+v", got.ExternalLinks)
	}
}

func TestNeoDBFetchMapsDetails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/book/live001" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"uuid": "live001",
			"type": "Edition",
			"category": "book",
			"display_title": "活着",
			"title": "活着",
			"description": "第一段<br>第二段 &amp; 更多",
			"cover_image_url": "https://neodb.social/m/book/live.jpg",
			"credits": [
				{"role": "author", "name": "余华"},
				{"role": "translator", "name": "Someone"},
				{"role": "publisher", "name": "作家出版社"}
			],
			"author": ["余华"],
			"translator": ["Someone"],
			"publisher": ["作家出版社"],
			"tags": ["c_小说", "n_中国"],
			"pub_house": "作家出版社",
			"release_date": "2012-08",
			"pages": 191,
			"isbn": "9787506365437",
			"external_resources": [
				{"url": "https://book.douban.com/subject/4913064/"},
				{"url": "https://www.goodreads.com/book/show/25731797"},
				{"url": "https://books.google.com/books?id=abc123"}
			]
		}`)
	}))
	defer srv.Close()

	provider := NewNeoDBProvider(srv.URL, "")
	media, err := provider.FetchByProviderKey(context.Background(), "neodb:live001")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if media.Domain != model.DomainLiterature || media.Title != "活着" {
		t.Fatalf("unexpected media: %+v", media)
	}
	if media.Description != "第一段\n第二段 & 更多" {
		t.Errorf("expected normalized description, got %q", media.Description)
	}
	if len(media.Creators) != 3 {
		t.Fatalf("expected author, translator and publisher, got %+v", media.Creators)
	}
	if media.Creators[1].Role != model.RoleTranslator || media.Creators[1].Name != "Someone" {
		t.Errorf("unexpected translator credit: %+v", media.Creators[1])
	}
	if media.ExternalIDs["google_books"] != "abc123" {
		t.Errorf("expected the Google Books id, got %+v", media.ExternalIDs)
	}
	if !hasExternalLink(media.ExternalLinks, "neodb", "NeoDB") {
		t.Errorf("expected a NeoDB link, got %+v", media.ExternalLinks)
	}
}

func TestNeoDBBusyIsNotNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	provider := NewNeoDBProvider(srv.URL, "")
	_, err := provider.Search(context.Background(), "活着", 5)
	var busy BusyError
	if !errors.As(err, &busy) {
		t.Fatalf("expected BusyError, got %v", err)
	}
	if busy.Service != "neodb" || busy.Status != http.StatusTooManyRequests {
		t.Errorf("unexpected busy error: %+v", busy)
	}
}

func TestParseIdentifierNeoDB(t *testing.T) {
	for _, tc := range []struct {
		in       string
		domain   string
		provider string
		key      string
	}{
		{"neodb:live001", model.DomainLiterature, "neodb", "live001"},
		{"pulsar:literature:neodb:live001", model.DomainLiterature, "neodb", "live001"},
		{"neodb-live001", model.DomainLiterature, "neodb", "live001"},
	} {
		domain, provider, key := parseIdentifier(tc.in)
		if domain != tc.domain || provider != tc.provider || key != tc.key {
			t.Errorf("%s: got (%q, %q, %q), want (%q, %q, %q)",
				tc.in, domain, provider, key, tc.domain, tc.provider, tc.key)
		}
	}
}

func TestNormalizeNeoDBKey(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"live001", "live001"},
		{"neodb:live001", "live001"},
		{"https://neodb.social/book/live001", "live001"},
		{"https://neodb.social/api/book/live001", "live001"},
		{"/api/book/live001", "live001"},
	} {
		if got := normalizeNeoDBKey(tc.in); got != tc.want {
			t.Errorf("normalizeNeoDBKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if strings.EqualFold(value, needle) {
			return true
		}
	}
	return false
}

func hasExternalLink(links []ExternalLink, platform, label string) bool {
	for _, link := range links {
		if link.Platform == platform && link.Label == label {
			return true
		}
	}
	return false
}
