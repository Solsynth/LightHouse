package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

// NeoDB (neodb.social) is an open, federated catalog with strong coverage of
// Chinese and translated literature: the books a Bangumi-only deployment
// cannot resolve, such as 活着 or 围城. Its public API needs no key; the rate
// limit is not published, so Pulsar spaces calls and identifies itself.
const (
	defaultNeoDBBase = "https://neodb.social"
	neodbInterval    = 500 * time.Millisecond
)

// NeoDBProvider answers the literature domain from NeoDB's book catalog.
type NeoDBProvider struct {
	client    *http.Client
	baseURL   string
	userAgent string
	limiter   *rateLimiter
}

// NewNeoDBProvider builds the literature provider. Empty values select the
// public NeoDB instance and the fleet User-Agent.
func NewNeoDBProvider(baseURL, userAgent string) *NeoDBProvider {
	if baseURL == "" {
		baseURL = defaultNeoDBBase
	}
	if userAgent == "" {
		userAgent = defaultUserAgent
	}
	return &NeoDBProvider{
		client:    &http.Client{Timeout: 10 * time.Second},
		baseURL:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		userAgent: userAgent,
		limiter:   &rateLimiter{interval: neodbInterval},
	}
}

func (p *NeoDBProvider) Name() string   { return "neodb" }
func (p *NeoDBProvider) Domain() string { return model.DomainLiterature }

// ── Wire shapes ────────────────────────────────────────────────────────────

type neodbCatalogItem struct {
	UUID              string          `json:"uuid"`
	Type              string          `json:"type"`
	URL               string          `json:"url"`
	Category          string          `json:"category"`
	ParentUUID        string          `json:"parent_uuid"`
	DisplayTitle      string          `json:"display_title"`
	Title             string          `json:"title"`
	Description       string          `json:"description"`
	Brief             string          `json:"brief"`
	CoverImageURL     string          `json:"cover_image_url"`
	ExternalResources []neodbResource `json:"external_resources"`
	Credits           []neodbCredit   `json:"credits"`
	Author            []string        `json:"author"`
	Translator        []string        `json:"translator"`
	Publisher         []string        `json:"publisher"`
	Tags              []string        `json:"tags"`
	Subtitle          *string         `json:"subtitle"`
	OrigTitle         *string         `json:"orig_title"`
	PubHouse          *string         `json:"pub_house"`
	ReleaseDate       *string         `json:"release_date"`
	PubYear           int             `json:"pub_year"`
	PubMonth          int             `json:"pub_month"`
	Format            *string         `json:"format"`
	Binding           *string         `json:"binding"`
	Price             *string         `json:"price"`
	Pages             int             `json:"pages"`
	Series            *string         `json:"series"`
	Imprint           *string         `json:"imprint"`
	Contents          *string         `json:"contents"`
	ISBN              *string         `json:"isbn"`
}

type neodbResource struct {
	URL string `json:"url"`
}

type neodbCredit struct {
	Role          string `json:"role"`
	Name          string `json:"name"`
	CharacterName string `json:"character_name"`
}

// ── Provider behaviour ─────────────────────────────────────────────────────

// FetchByProviderKey resolves one book edition by its NeoDB UUID. A full
// /book/<uuid> URL is accepted as well, because a client may copy the link
// rather than the identifier.
func (p *NeoDBProvider) FetchByProviderKey(ctx context.Context, key string) (*UnifiedMedia, error) {
	key = normalizeNeoDBKey(key)
	if key == "" || strings.ContainsAny(key, "/?#") {
		return nil, fmt.Errorf("invalid neodb book id: %s", key)
	}

	var item neodbCatalogItem
	if err := p.do(ctx, "/api/book/"+url.PathEscape(key), &item); err != nil {
		return nil, err
	}
	if strings.TrimSpace(item.UUID) == "" {
		item.UUID = key
	}
	media := p.toUnified(item)
	return &media, nil
}

// Search asks NeoDB's book catalog. Manga and comic volumes share the same
// upstream category as literature, so rows carrying a comic tag are dropped:
// those belong to the book domain's Bangumi watchlist, not the reading shelf.
func (p *NeoDBProvider) Search(ctx context.Context, query string, limit int) ([]UnifiedMedia, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}

	var answer struct {
		Data  []neodbCatalogItem `json:"data"`
		Count int                `json:"count"`
		Pages int                `json:"pages"`
	}
	path := "/api/catalog/search?category=book&page=1&query=" + url.QueryEscape(query)
	if err := p.do(ctx, path, &answer); err != nil {
		return nil, err
	}

	results := make([]UnifiedMedia, 0, limit)
	for _, item := range answer.Data {
		if strings.TrimSpace(item.UUID) == "" || neodbLooksLikeComic(item) {
			continue
		}
		if len(results) >= limit {
			break
		}
		results = append(results, p.toUnified(item))
	}
	return results, nil
}

func (p *NeoDBProvider) do(ctx context.Context, path string, dst any) error {
	if err := p.limiter.wait(ctx); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", p.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		return BusyError{Service: "neodb", Status: resp.StatusCode}
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("neodb returned status %d: %s", resp.StatusCode, path)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("neodb returned status %d", resp.StatusCode)
	}

	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(dst)
}

// ── Mapping ────────────────────────────────────────────────────────────────

func (p *NeoDBProvider) toUnified(item neodbCatalogItem) UnifiedMedia {
	key := strings.TrimSpace(item.UUID)
	title := firstNonEmptyString(item.DisplayTitle, item.Title)
	if title == "" {
		title = "NeoDB " + key
	}

	creators := neodbCreators(item)
	externalIDs, links := neodbExternal(item, p.baseURL)

	return UnifiedMedia{
		URN:           fmt.Sprintf("pulsar:%s:neodb:%s", model.DomainLiterature, key),
		Domain:        model.DomainLiterature,
		Slug:          fmt.Sprintf("neodb-%s", key),
		Title:         title,
		Subtitle:      neodbSubtitle(creators),
		Caption:       neodbCaption(item),
		Description:   neodbDescription(item),
		ArtworkURL:    strings.TrimSpace(item.CoverImageURL),
		ReleaseDate:   neodbReleaseDate(item),
		Genres:        neodbGenres(item),
		ExternalIDs:   externalIDs,
		ExternalLinks: links,
		Creators:      creators,
	}
}

func neodbDescription(item neodbCatalogItem) string {
	text := strings.TrimSpace(item.Description)
	if text == "" {
		text = item.Brief
	}
	return neodbPlainText(text)
}

func neodbCaption(item neodbCatalogItem) string {
	parts := make([]string, 0, 3)
	if publisher := neodbPublisher(item); publisher != "" {
		parts = append(parts, publisher)
	}
	if year := neodbYear(item); year != "" {
		parts = append(parts, year)
	}
	if item.Pages > 0 {
		parts = append(parts, fmt.Sprintf("%d pages", item.Pages))
	}
	return strings.Join(parts, " · ")
}

func neodbPublisher(item neodbCatalogItem) string {
	if item.PubHouse != nil {
		if name := strings.TrimSpace(*item.PubHouse); name != "" {
			return name
		}
	}
	for _, name := range item.Publisher {
		if name = strings.TrimSpace(name); name != "" {
			return name
		}
	}
	return ""
}

func neodbReleaseDate(item neodbCatalogItem) string {
	if item.ReleaseDate != nil {
		if date := strings.TrimSpace(*item.ReleaseDate); date != "" {
			return date
		}
	}
	if item.PubYear > 0 {
		if item.PubMonth > 0 {
			return fmt.Sprintf("%04d-%02d", item.PubYear, item.PubMonth)
		}
		return strconv.Itoa(item.PubYear)
	}
	return ""
}

func neodbYear(item neodbCatalogItem) string {
	if item.PubYear > 0 {
		return strconv.Itoa(item.PubYear)
	}
	if item.ReleaseDate != nil {
		date := strings.TrimSpace(*item.ReleaseDate)
		if len(date) >= 4 {
			return date[:4]
		}
	}
	return ""
}

// neodbGenres turns NeoDB's folksonomy into a short genre list. The a_/p_
// facets name the creator and publisher already present in the credits, c_/n_
// facets carry the useful category and nationality, and bare years are
// popularity metadata rather than genre.
func neodbGenres(item neodbCatalogItem) []string {
	noise := make(map[string]bool)
	addNoise := func(values ...string) {
		for _, value := range values {
			if value = strings.ToLower(strings.TrimSpace(value)); value != "" {
				noise[value] = true
			}
		}
	}
	addNoise(item.DisplayTitle, item.Title)
	for _, values := range [][]string{item.Author, item.Translator, item.Publisher} {
		addNoise(values...)
	}
	for _, credit := range item.Credits {
		addNoise(credit.Name)
	}

	genres := make([]string, 0, 8)
	seen := make(map[string]bool)
	for _, tag := range item.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		lower := strings.ToLower(tag)
		switch {
		case strings.HasPrefix(lower, "a_"), strings.HasPrefix(lower, "p_"), strings.HasPrefix(lower, "i "):
			continue
		case lower[0] >= '0' && lower[0] <= '9':
			// The search index prefixes its category facets with 1/2/3 and
			// bare years are popularity metadata, not genre.
			continue
		case strings.HasPrefix(lower, "c_"), strings.HasPrefix(lower, "n_"):
			tag = tag[2:]
			lower = strings.ToLower(tag)
		}
		if tag = strings.TrimSpace(tag); tag == "" || noise[lower] || seen[lower] {
			continue
		}
		seen[lower] = true
		genres = append(genres, tag)
		if len(genres) >= 8 {
			break
		}
	}
	return genres
}

func neodbCreators(item neodbCatalogItem) []model.CreatorCredit {
	creators := make([]model.CreatorCredit, 0, len(item.Credits)+len(item.Translator))
	seen := make(map[string]bool)
	add := func(name, role string) {
		name = strings.TrimSpace(name)
		if name == "" || role == "" {
			return
		}
		key := strings.ToLower(name) + "\x00" + role
		if seen[key] {
			return
		}
		seen[key] = true
		creators = append(creators, model.CreatorCredit{Name: name, Role: role})
	}

	for _, credit := range item.Credits {
		add(credit.Name, neodbCreditRole(credit.Role))
	}
	// Credits normally carry the translated names; the arrays are the
	// fallback for rows that have none. Translators are appended either way
	// because the credits sometimes omit them.
	if len(creators) == 0 {
		for _, name := range item.Author {
			add(name, model.RoleAuthor)
		}
		for _, name := range item.Publisher {
			add(name, model.RolePublisher)
		}
	}
	for _, name := range item.Translator {
		add(name, model.RoleTranslator)
	}
	return creators
}

func neodbCreditRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "author", "writer":
		return model.RoleAuthor
	case "translator":
		return model.RoleTranslator
	case "publisher":
		return model.RolePublisher
	case "illustrator", "artist", "cover artist":
		return model.RoleArtist
	case "editor", "compiler", "contributor":
		return model.RoleAuthor
	default:
		return ""
	}
}

// neodbSubtitle picks the credit a reader expects under the title: the author
// first, then the translator, then the publisher.
func neodbSubtitle(creators []model.CreatorCredit) string {
	for _, role := range []string{model.RoleAuthor, model.RoleTranslator, model.RolePublisher} {
		names := make([]string, 0, 3)
		for _, credit := range creators {
			if credit.Role != role || credit.Name == "" {
				continue
			}
			names = append(names, credit.Name)
			if len(names) == 3 {
				break
			}
		}
		if len(names) > 0 {
			return strings.Join(names, ", ")
		}
	}
	if len(creators) > 0 {
		return creators[0].Name
	}
	return ""
}

func neodbExternal(item neodbCatalogItem, baseURL string) (map[string]string, []ExternalLink) {
	ids := make(map[string]string)
	links := make([]ExternalLink, 0, 1+len(item.ExternalResources))

	key := strings.TrimSpace(item.UUID)
	if key != "" {
		ids["neodb"] = key
		site := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if site == "" {
			site = defaultNeoDBBase
		}
		links = append(links, ExternalLink{
			Platform: "neodb",
			Label:    "NeoDB",
			URL:      site + "/book/" + url.PathEscape(key),
		})
	}
	if isbn := strings.TrimSpace(deref(item.ISBN)); isbn != "" {
		ids["isbn"] = isbn
	}

	for _, resource := range item.ExternalResources {
		raw := strings.TrimSpace(resource.URL)
		if raw == "" {
			continue
		}
		platform, label, value := neodbExternalResource(raw)
		if platform == "" {
			continue
		}
		if value != "" {
			ids[platform] = value
		}
		links = append(links, ExternalLink{Platform: platform, Label: label, URL: raw})
	}
	return ids, links
}

func neodbExternalResource(raw string) (platform, label, id string) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", "", ""
	}
	host := strings.ToLower(parsed.Host)
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	after := func(marker string) string {
		for index, part := range parts {
			if strings.EqualFold(part, marker) && index+1 < len(parts) {
				return parts[index+1]
			}
		}
		return ""
	}

	switch {
	case strings.Contains(host, "douban.com"):
		return "douban", "Douban", after("subject")
	case strings.Contains(host, "goodreads.com"):
		return "goodreads", "Goodreads", after("show")
	case strings.Contains(host, "google."):
		return "google_books", "Google Books", parsed.Query().Get("id")
	case strings.Contains(host, "openlibrary.org"):
		return "openlibrary", "Open Library", after("works")
	}
	return "", "", ""
}

// neodbLooksLikeComic drops the manga and comic volumes NeoDB files under the
// same book category as literature.
func neodbLooksLikeComic(item neodbCatalogItem) bool {
	for _, tag := range item.Tags {
		if neodbComicTags[strings.ToLower(strings.TrimSpace(tag))] {
			return true
		}
	}
	return false
}

var neodbComicTags = map[string]bool{
	"漫画":     true,
	"漫畫":     true,
	"manga":  true,
	"comic":  true,
	"comics": true,
	"动漫":     true,
	"動漫":     true,
	"日漫":     true,
	"日本漫画":   true,
	"日本漫畫":   true,
	"少年漫画":   true,
	"少年漫畫":   true,
	"少女漫画":   true,
	"少女漫畫":   true,
	"青年漫画":   true,
	"青年漫畫":   true,
	"国漫":     true,
	"國漫":     true,
	"港漫":     true,
	"韩漫":     true,
	"韓漫":     true,
	"卡通漫画":   true,
	"黑白漫画":   true,
	"黑白漫畫":   true,
}

// normalizeNeoDBKey accepts either a bare UUID or a copied NeoDB URL.
func normalizeNeoDBKey(key string) string {
	key = strings.TrimSpace(key)
	key = strings.TrimPrefix(key, "neodb:")
	key = strings.TrimPrefix(key, "neodb-")
	if strings.Contains(key, "://") {
		if parsed, err := url.Parse(key); err == nil {
			key = strings.Trim(parsed.Path, "/")
		}
	} else {
		key = strings.Trim(key, "/")
	}
	key = strings.TrimPrefix(key, "api/")
	key = strings.TrimPrefix(key, "book/")
	return strings.TrimSpace(key)
}

// neodbPlainText turns NeoDB's HTML-bearing descriptions into the plain text
// the catalog and share page render.
func neodbPlainText(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	raw = html.UnescapeString(raw)
	raw = strings.NewReplacer(
		"<br>", "\n", "<br/>", "\n", "<br />", "\n",
		"</p>", "\n", "</div>", "\n",
	).Replace(raw)

	var text strings.Builder
	inTag := false
	for _, r := range raw {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			text.WriteRune(r)
		}
	}

	out := text.String()
	out = strings.ReplaceAll(out, "\r\n", "\n")
	out = strings.ReplaceAll(out, "\r", "\n")
	out = strings.ReplaceAll(out, "\u00a0", " ")
	return strings.TrimSpace(out)
}
