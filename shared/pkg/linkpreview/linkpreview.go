// Package linkpreview extracts the links a post or chat message should expand
// into OpenGraph preview cards.
//
// It mirrors DysonNetwork's C# helpers: links inside markdown link targets are
// ignored, trailing punctuation is trimmed, links to the Solian site itself are
// skipped, and the embed dictionary keeps the snake_case wire shape clients
// already consume.
package linkpreview

import (
	"net/url"
	"regexp"
	"strings"
	"time"
)

// selfHostedDomain is the apex domain of the Solian site; links to it and its
// subdomains are rendered natively by the clients.
const selfHostedDomain = "solian.app"

// linkPattern matches absolute http(s) links outside whitespace and HTML tags.
var linkPattern = regexp.MustCompile(`(?i)https?://[^\s<]+`)

// ExtractURLs returns up to max normalized links from content. Links to the
// configured site URL (and to solian.app) are skipped. Duplicates are dropped
// case-insensitively, like the C# ExtractPreviewUrls.
func ExtractURLs(content string, max int, siteURL string) []string {
	if max <= 0 || content == "" {
		return nil
	}
	matches := linkPattern.FindAllStringIndex(content, -1)
	if len(matches) == 0 {
		return nil
	}

	urls := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		// The C# regex used (?<!\]\() so a markdown link target is not
		// expanded twice.
		if match[0] >= 2 && content[match[0]-2:match[0]] == "](" {
			continue
		}
		normalized, ok := Normalize(content[match[0]:match[1]], siteURL)
		if !ok {
			continue
		}
		key := strings.ToLower(normalized)
		if seen[key] {
			continue
		}
		seen[key] = true
		urls = append(urls, normalized)
		if len(urls) >= max {
			break
		}
	}
	return urls
}

// Normalize trims punctuation and URL fragments from raw, validates it as an
// absolute http(s) URL and rejects links that point back at the Solian site.
func Normalize(raw, siteURL string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimRight(trimmed, ".,;:!?")
	for len(trimmed) > 0 && strings.ContainsRune(")]}>\"'", rune(trimmed[len(trimmed)-1])) {
		trailing := trimmed[len(trimmed)-1]
		if trailing == ')' && strings.Count(trimmed, "(") >= strings.Count(trimmed, ")") {
			break
		}
		trimmed = trimmed[:len(trimmed)-1]
	}
	if trimmed == "" {
		return "", false
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return "", false
	}
	if !strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https") {
		return "", false
	}
	if IsSelfHostedHost(parsed.Hostname(), siteURL) {
		return "", false
	}
	return parsed.String(), true
}

// IsSelfHostedHost reports whether host is the configured site host, the
// solian.app apex domain or a subdomain of either.
func IsSelfHostedHost(host, siteURL string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, base := range []string{selfHostedDomain, siteHost(siteURL)} {
		if base == "" {
			continue
		}
		if host == base || strings.HasSuffix(host, "."+base) {
			return true
		}
	}
	return false
}

func siteHost(siteURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(siteURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

// Preview is the scraper output the embed dictionary is built from.
type Preview struct {
	URL           string
	Title         string
	Description   string
	ImageURL      string
	FaviconURL    string
	SiteName      string
	ContentType   string
	Author        string
	PublishedDate *time.Time
}

// Embed converts a preview into the snake_case embed dictionary stored in a
// post or message `meta.embeds` list. Missing values stay nil, matching the C#
// serializer that wrote every property.
func Embed(preview Preview) map[string]any {
	var published any
	if preview.PublishedDate != nil {
		published = preview.PublishedDate.UTC().Format(time.RFC3339Nano)
	}
	return map[string]any{
		"type":           "link",
		"url":            preview.URL,
		"title":          nullable(preview.Title),
		"description":    nullable(preview.Description),
		"image_url":      nullable(preview.ImageURL),
		"favicon_url":    nullable(preview.FaviconURL),
		"site_name":      nullable(preview.SiteName),
		"content_type":   nullable(preview.ContentType),
		"author":         nullable(preview.Author),
		"published_date": published,
	}
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}
