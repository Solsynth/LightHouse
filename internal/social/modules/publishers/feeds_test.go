package publishers

import (
	"testing"
)

func TestParseFeedFormats(t *testing.T) {
	rss := []byte(`<?xml version="1.0"?><rss version="2.0"><channel>
<item><title>First post</title><link>https://blog.example.com/a</link><description>Hello &amp; welcome</description><pubDate>Tue, 02 Dec 2025 10:00:00 GMT</pubDate></item>
<item><title>Second</title><link>https://blog.example.com/b</link><pubDate>Wed, 03 Dec 2025 09:00:00 +0800</pubDate></item>
</channel></rss>`)

	atom := []byte(`<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom">
<entry><title>Atom one</title><link rel="alternate" type="text/html" href="https://blog.example.com/x"/><link rel="self" href="https://blog.example.com/feed"/><summary>&lt;p&gt;Rich &lt;b&gt;text&lt;/b&gt;&lt;/p&gt;</summary><updated>2025-12-04T08:00:00Z</updated></entry>
</feed>`)

	rdf := []byte(`<?xml version="1.0"?><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/">
<item><title>RDF one</title><link>https://blog.example.com/r</link><description>Body</description></item>
</rdf:RDF>`)

	rssItems, err := parseFeed(rss)
	if err != nil || len(rssItems) != 2 {
		t.Fatalf("rss parse = %v items, err %v", len(rssItems), err)
	}
	if rssItems[0].Date.Before(rssItems[1].Date) {
		t.Fatalf("rss items not sorted newest first: %v", rssItems)
	}
	for _, item := range rssItems {
		if item.Link == "https://blog.example.com/a" && item.Summary != "Hello & welcome" {
			t.Fatalf("rss summary = %q", item.Summary)
		}
	}

	items, err := parseFeed(atom)
	if err != nil || len(items) != 1 {
		t.Fatalf("atom parse = %v items, err %v", len(items), err)
	}
	if items[0].Link != "https://blog.example.com/x" {
		t.Fatalf("atom link = %q, want the alternate link", items[0].Link)
	}
	if items[0].Summary != "Rich text" {
		t.Fatalf("atom summary = %q, want markup stripped", items[0].Summary)
	}

	if items, err := parseFeed(rdf); err != nil || len(items) != 1 {
		t.Fatalf("rdf parse = %v items, err %v", len(items), err)
	} else if items[0].Link != "https://blog.example.com/r" {
		t.Fatalf("rdf link = %q", items[0].Link)
	}
}

func TestParseFeedTimeLayouts(t *testing.T) {
	if parseFeedTime("Tue, 02 Dec 2025 10:00:00 GMT").IsZero() {
		t.Fatal("RFC1123 pubDate not parsed")
	}
	if parseFeedTime("2025-12-04T08:00:00Z").IsZero() {
		t.Fatal("RFC3339 updated not parsed")
	}
	if !parseFeedTime("", "not a date").IsZero() {
		t.Fatal("garbage dates must stay zero")
	}
}

func TestFeedHostBelongs(t *testing.T) {
	cases := []struct {
		host, domain string
		want         bool
	}{
		{"blog.example.com", "example.com", true},
		{"example.com", "example.com", true},
		{"example.com", "blog.example.com", false},
		{"notexample.com", "example.com", false},
		{"evil.com", "example.com", false},
		{"", "example.com", false},
		{"blog.example.com.", "example.com", true},
	}
	for _, tc := range cases {
		if got := feedHostBelongs(tc.host, tc.domain); got != tc.want {
			t.Fatalf("feedHostBelongs(%q, %q) = %v, want %v", tc.host, tc.domain, got, tc.want)
		}
	}
}
