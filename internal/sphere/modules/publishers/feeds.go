package publishers

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/httpx"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

// feedSyncInterval is how often the periodic job pulls every attached feed.
const feedSyncInterval = 15 * time.Minute

// feedItemsPerSync caps how many new posts one sync run creates per feed, so
// a first sync of an old archive cannot flood the timeline.
const feedItemsPerSync = 5

// feedHTTPTimeout bounds one feed fetch.
const feedHTTPTimeout = 15 * time.Second

const feedSource = "rss"

var feedTagPattern = regexp.MustCompile(`<[^>]*>`)

// ---------------------------------------------------------------------------
// HTTP handlers
// ---------------------------------------------------------------------------

func (i *instance) handleSetDomainFeed(c *gin.Context) {
	accountID, ok := i.accountID(c)
	if !ok {
		return
	}
	var request setFeedRequest
	if !httpx.BindJSON(c, &request) {
		return
	}
	publisher, ok := i.publisherOr404(c, c.Param("name"))
	if !ok {
		return
	}
	if !i.isMemberWithRole(c.Request.Context(), publisher.ID, accountID, roleManager) {
		i.forbidden(c, "You need at least be a manager to manage domain feeds.")
		return
	}
	var record store.PublisherVerifiedDomainEntity
	if err := i.store.DB.WithContext(c.Request.Context()).
		Where("id = ? AND publisher_id = ?", c.Param("domainId"), publisher.ID).
		First(&record).Error; err != nil {
		i.notFound(c)
		return
	}
	if record.Status != domainVerified {
		i.badRequest(c, "PUBLISHER_DOMAIN_NOT_VERIFIED", "Attach a feed only after the domain is verified.")
		return
	}
	feedURL := strings.TrimSpace(request.FeedURL)
	if feedURL == "" {
		i.badRequest(c, "PUBLISHER_FEED_REQUIRED", "Feed URL is required.")
		return
	}
	parsed, err := url.Parse(feedURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		i.badRequest(c, "PUBLISHER_FEED_INVALID_URL", "Feed URL must be a valid http(s) URL.")
		return
	}
	if !feedHostBelongs(parsed.Hostname(), record.Domain) {
		i.badRequest(c, "PUBLISHER_FEED_HOST_MISMATCH", "The feed must live on the verified domain or one of its subdomains.")
		return
	}
	if i.domains != nil {
		if allowed, err := i.domains.ValidateURL(c.Request.Context(), feedURL); err == nil && !allowed {
			i.badRequest(c, "PUBLISHER_FEED_BLOCKED", "This feed URL is blocked.")
			return
		}
	}

	record.FeedURL = &feedURL
	record.FeedLastError = nil
	now := time.Now().UTC()
	record.FeedSyncedAt = &now
	if err := i.store.DB.WithContext(c.Request.Context()).Save(&record).Error; err != nil {
		i.internal(c)
		return
	}

	// Kick an immediate sync so the publisher sees the imported posts without
	// waiting for the next tick.
	jobCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	go func() {
		defer cancel()
		if err := i.syncPublisherFeed(jobCtx, record.ID); err != nil {
			i.log.Warn("publisher feed sync failed", "domain", record.Domain, "error", err)
		}
	}()

	httpx.OK(c, domainModel(&record))
}

func (i *instance) handleRemoveDomainFeed(c *gin.Context) {
	accountID, ok := i.accountID(c)
	if !ok {
		return
	}
	publisher, ok := i.publisherOr404(c, c.Param("name"))
	if !ok {
		return
	}
	if !i.isMemberWithRole(c.Request.Context(), publisher.ID, accountID, roleManager) {
		i.forbidden(c, "You need at least be a manager to manage domain feeds.")
		return
	}
	var record store.PublisherVerifiedDomainEntity
	if err := i.store.DB.WithContext(c.Request.Context()).
		Where("id = ? AND publisher_id = ?", c.Param("domainId"), publisher.ID).
		First(&record).Error; err != nil {
		i.notFound(c)
		return
	}
	record.FeedURL = nil
	record.FeedLastError = nil
	if err := i.store.DB.WithContext(c.Request.Context()).Save(&record).Error; err != nil {
		i.internal(c)
		return
	}
	httpx.NoContent(c)
}

// ---------------------------------------------------------------------------
// Periodic sync
// ---------------------------------------------------------------------------

func (i *instance) syncPublisherFeeds(ctx context.Context) error {
	var rows []store.PublisherVerifiedDomainEntity
	if err := i.store.DB.WithContext(ctx).
		Where("feed_url IS NOT NULL AND status = ?", domainVerified).
		Find(&rows).Error; err != nil {
		return err
	}
	for index := range rows {
		if err := i.syncPublisherFeed(ctx, rows[index].ID); err != nil {
			i.log.Warn("publisher feed sync failed", "domain", rows[index].Domain, "error", err)
		}
	}
	return nil
}

// syncPublisherFeed pulls one feed and creates a blog link post for every
// item the publisher has not imported yet.
func (i *instance) syncPublisherFeed(ctx context.Context, domainID uuid.UUID) error {
	var record store.PublisherVerifiedDomainEntity
	if err := i.store.DB.WithContext(ctx).First(&record, "id = ?", domainID).Error; err != nil {
		return err
	}
	if record.FeedURL == nil || record.Status != domainVerified {
		return nil
	}
	if i.composer == nil {
		return errors.New("post composer port unavailable")
	}

	items, err := fetchFeed(ctx, *record.FeedURL)
	if err != nil {
		if saveErr := i.saveFeedSyncResult(ctx, record.ID, err); saveErr != nil {
			i.log.Warn("publisher feed status update failed", "domain", record.Domain, "error", saveErr)
		}
		return err
	}
	if err := i.saveFeedSyncResult(ctx, record.ID, nil); err != nil {
		i.log.Warn("publisher feed status update failed", "domain", record.Domain, "error", err)
	}

	created := 0
	for _, item := range items {
		if created >= feedItemsPerSync {
			break
		}
		if item.Link == "" || item.Title == "" {
			continue
		}
		if !i.feedLinkAllowed(ctx, record.Domain, item.Link) {
			continue
		}
		wasCreated, err := i.composer.CreateLinkPost(ctx, record.PublisherID, item.Link, item.Title, item.Summary, feedSource)
		if err != nil {
			i.log.Warn("publisher feed item import failed", "domain", record.Domain, "link", item.Link, "error", err)
			continue
		}
		if wasCreated {
			created++
		}
	}
	return nil
}

// feedLinkAllowed keeps the same rule the manual blog post flow enforces:
// link posts only point at the publisher's verified domain or subdomains,
// and never at a blocked domain.
func (i *instance) feedLinkAllowed(ctx context.Context, domain, rawLink string) bool {
	parsed, err := url.Parse(rawLink)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return false
	}
	if !feedHostBelongs(parsed.Hostname(), domain) {
		return false
	}
	if i.domains != nil {
		if allowed, err := i.domains.ValidateURL(ctx, rawLink); err == nil && !allowed {
			return false
		}
	}
	return true
}

// feedHostBelongs accepts the verified domain itself or any of its
// subdomains, so `blog.example.com` may host a feed for `example.com`.
func feedHostBelongs(host, domain string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	if host == "" || domain == "" {
		return false
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func (i *instance) saveFeedSyncResult(ctx context.Context, domainID uuid.UUID, fetchErr error) error {
	updates := map[string]any{"feed_synced_at": time.Now().UTC()}
	if fetchErr != nil {
		message := fetchErr.Error()
		updates["feed_last_error"] = &message
	} else {
		updates["feed_last_error"] = nil
	}
	return i.store.DB.WithContext(ctx).Model(&store.PublisherVerifiedDomainEntity{}).
		Where("id = ?", domainID).Updates(updates).Error
}

// ---------------------------------------------------------------------------
// Feed fetching and parsing (RSS 2.0, RSS 1.0/RDF and Atom)
// ---------------------------------------------------------------------------

type feedItem struct {
	Title   string
	Link    string
	Summary string
	Date    time.Time
}

type feedDoc struct {
	XMLName xml.Name
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	Items   []rssItem   `xml:"item"`  // RSS 1.0 (RDF) places items at the root.
	Entries []atomEntry `xml:"entry"` // Atom
}

// rssItem covers RSS 2.0 and RSS 1.0 (RDF), where the link is the element
// text.
type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
}

// atomEntry covers Atom, where the link carries the URL in its href.
type atomEntry struct {
	Title     string     `xml:"title"`
	Links     []atomLink `xml:"link"`
	Summary   string     `xml:"summary"`
	Content   string     `xml:"content"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

func fetchFeed(ctx context.Context, feedURL string) ([]feedItem, error) {
	parsed, err := url.Parse(feedURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return nil, errors.New("invalid feed url")
	}
	if _, err := resolvePublicHosts(ctx, parsed.Hostname()); err != nil {
		return nil, err
	}

	client := &http.Client{
		Timeout:   feedHTTPTimeout,
		Transport: publicTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			_, err := resolvePublicHosts(ctx, req.URL.Hostname())
			return err
		},
	}
	resp, err := client.Get(feedURL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("feed returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return parseFeed(body)
}

// parseFeed decodes an RSS 2.0, RSS 1.0 (RDF) or Atom document into items,
// newest first.
func parseFeed(body []byte) ([]feedItem, error) {
	var doc feedDoc
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("feed is not valid RSS or Atom: %w", err)
	}
	items := make([]feedItem, 0, len(doc.Channel.Items)+len(doc.Items)+len(doc.Entries))
	for _, entry := range append(doc.Channel.Items, doc.Items...) {
		items = append(items, feedItem{
			Title:   strings.TrimSpace(entry.Title),
			Link:    strings.TrimSpace(entry.Link),
			Summary: stripFeedMarkup(entry.Description),
			Date:    parseFeedTime(entry.PubDate),
		})
	}
	for _, entry := range doc.Entries {
		link := ""
		for _, atom := range entry.Links {
			if (atom.Rel == "" || atom.Rel == "alternate") && atom.Type != "application/atom+xml" {
				link = atom.Href
				break
			}
		}
		summary := entry.Summary
		if summary == "" {
			summary = entry.Content
		}
		items = append(items, feedItem{
			Title:   strings.TrimSpace(entry.Title),
			Link:    strings.TrimSpace(link),
			Summary: stripFeedMarkup(summary),
			Date:    parseFeedTime(entry.Published, entry.Updated),
		})
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].Date.After(items[b].Date) })
	return items, nil
}

// stripFeedMarkup removes HTML tags RSS descriptions commonly carry and
// collapses the whitespace they leave behind; entity decoding is handled by
// the XML parser.
func stripFeedMarkup(value string) string {
	if value == "" {
		return value
	}
	if strings.ContainsRune(value, '<') {
		value = feedTagPattern.ReplaceAllString(value, " ")
	}
	return strings.Join(strings.Fields(value), " ")
}

func parseFeedTime(values ...string) time.Time {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, time.RFC822Z, time.RFC822, "Mon, 2 Jan 2006 15:04:05 -0700"} {
			if parsed, err := time.Parse(layout, value); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}
