package linkpreview

import (
	"testing"
	"time"
)

func TestExtractURLsMirrorsCSharpRules(t *testing.T) {
	content := "see https://example.com/a_(b)), also [docs](https://docs.example.org/x). " +
		"dupe https://EXAMPLE.com/a_(b) and https://third.example/x."

	urls := ExtractURLs(content, 3, "https://app.solian.app")
	want := []string{"https://example.com/a_(b)", "https://third.example/x"}
	if len(urls) != len(want) {
		t.Fatalf("urls = %#v, want %#v", urls, want)
	}
	for i := range want {
		if urls[i] != want[i] {
			t.Errorf("urls[%d] = %q, want %q", i, urls[i], want[i])
		}
	}
}

func TestExtractURLsSkipsSelfHosted(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"apex", "https://solian.app/post/1"},
		{"subdomain", "https://app.solian.app/post/1"},
		{"configured site", "https://social.example.org/post/1"},
	}
	for _, test := range tests {
		if urls := ExtractURLs(test.content, 3, "https://social.example.org"); len(urls) != 0 {
			t.Errorf("%s: urls = %#v, want none", test.name, urls)
		}
	}
}

func TestNormalizeTrimsPunctuationAndKeepsBalancedParens(t *testing.T) {
	tests := map[string]string{
		"https://example.com/x.":         "https://example.com/x",
		"https://example.com/x).":        "https://example.com/x",
		"https://example.com/x_(y).":     "https://example.com/x_(y)",
		"https://example.com/x)]}>'\",;": "https://example.com/x",
	}
	for input, want := range tests {
		got, ok := Normalize(input, "")
		if !ok || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q true", input, got, ok, want)
		}
	}
}

func TestNormalizeRejectsNonHTTPAndRelative(t *testing.T) {
	for _, input := range []string{"ftp://example.com/x", "/relative", "mailto:a@example.com", ""} {
		if _, ok := Normalize(input, ""); ok {
			t.Errorf("Normalize(%q) accepted, want rejected", input)
		}
	}
}

func TestEmbedKeepsWireShape(t *testing.T) {
	published := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	embed := Embed(Preview{
		URL:           "https://example.com",
		Title:         "Title",
		ImageURL:      "https://example.com/og.png",
		PublishedDate: &published,
	})

	if embed["type"] != "link" || embed["url"] != "https://example.com" {
		t.Errorf("embed = %#v", embed)
	}
	if embed["title"] != "Title" {
		t.Errorf("title = %#v", embed["title"])
	}
	if embed["description"] != nil || embed["favicon_url"] != nil || embed["author"] != nil {
		t.Errorf("empty fields should be nil: %#v", embed)
	}
	if embed["published_date"] != published.Format(time.RFC3339Nano) {
		t.Errorf("published_date = %#v", embed["published_date"])
	}
}
