package store

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

// Catalog fingerprints.
//
// A catalog write names a recording two ways: the writer's own key (provider +
// provider_key) and the song's metadata. Keys are per-device facts — two
// phones holding the same NetEase or Apple Music account mint different ones —
// so the key probe alone leaves one recording as two rows, and a heart set on
// one device never matches the other's list. The fingerprint is the metadata
// half: artist and title folded to one spelling, matching the client's own
// `trackBaseFingerprint`, so the same song lands on the same row whichever
// device wrote it.
//
// The length is deliberately not part of it. Two services time one master a
// few seconds apart, and a length mismatch must not split a heart in half —
// the exact-title probe that already existed has the same rule.

// Bracketed credits vary by source (`(feat. X)`, `[Remastered 2011]`,
// `{Live}`, `（Live）`, `【电影主题曲】`) and say nothing about which song it is.
var (
	catalogBracketed    = regexp.MustCompile(`[\(\[\{（【「『][^\)\]\}）】」』]*[\)\]\}）】」』]`)
	catalogTitleSuffix  = regexp.MustCompile(`(?i)\s*[-–—/]\s*(?:(?:\d{4}\s+)?remaster(?:ed)?(?:\s*\d{4})?|live(?:\s+.*)?|radio\s+edit|single\s+version|album\s+version|original\s+mix|mono|stereo|deluxe(?:\s+edition)?).*$`)
	catalogFeaturedTail = regexp.MustCompile(`(?i)\s*(?:[-–—/]\s*)?(?:feat\.?|ft\.?|featuring)\s+.*$`)
	catalogNonWord      = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// catalogTitleKey returns the normalized title alone, for cross-provider
// matching where two services spell or romanize the artist differently.
func catalogTitleKey(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	return normalizeCatalogName(title, false)
}

var catalogArtistConnectorWords = map[string]struct{}{
	"and":       {},
	"with":      {},
	"vs":        {},
	"x":         {},
	"feat":      {},
	"ft":        {},
	"featuring": {},
}

// catalogArtistWords splits an artist credit into normalized words, matching
// the client's `trackArtistWords` so multi-artist credits separated by `/`,
// `&`, `,`, `、`, `and`, `with`, or `x` can be compared across providers.
func catalogArtistWords(artist string) map[string]struct{} {
	stripped := catalogFeaturedTail.ReplaceAllString(artist, " ")
	var b strings.Builder
	b.Grow(len(stripped))
	for _, r := range stripped {
		b.WriteRune(unicode.ToLower(foldDiacritic(r)))
	}
	words := map[string]struct{}{}
	for _, part := range catalogNonWord.Split(b.String(), -1) {
		if part == "" {
			continue
		}
		if _, isConnector := catalogArtistConnectorWords[part]; isConnector {
			continue
		}
		words[part] = struct{}{}
	}
	return words
}

// couldBeSameAct reports whether two artist credits could name the same act
// across providers (e.g. "周杰伦 / 费玉清" vs "周杰伦", or "A & B" vs "A").
func couldBeSameAct(a, b string) bool {
	wa := catalogArtistWords(a)
	wb := catalogArtistWords(b)
	if len(wa) == 0 || len(wb) == 0 {
		return true
	}
	if isSubsetWords(wa, wb) || isSubsetWords(wb, wa) {
		return true
	}
	na := normalizeCatalogName(a, true)
	nb := normalizeCatalogName(b, true)
	if na == "" || nb == "" {
		return true
	}
	if strings.Contains(na, nb) || strings.Contains(nb, na) {
		return true
	}
	for w := range wa {
		if _, ok := wb[w]; ok && len([]rune(w)) >= 4 {
			return true
		}
	}
	return false
}

func isSubsetWords(sub, sup map[string]struct{}) bool {
	for w := range sub {
		if _, ok := sup[w]; !ok {
			return false
		}
	}
	return true
}

// sameTrackRecording reports whether two catalog items represent the same
// recording across different media library providers (e.g. Apple Music and
// NetEase Cloud Music). Mirrors the client's `TrackIdentity.couldBeSameRecording`:
//   - exact provider_key or exact normalized artist+title fingerprint;
//   - otherwise, identical normalized title plus either overlapping artist
//     credits (within 10s duration tolerance) or matching duration within 4s
//     (handling romanized / translated artist names across providers).
func sameTrackRecording(a, b *model.CatalogItem) bool {
	if a == nil || b == nil {
		return false
	}
	if a.ID != uuid.Nil && a.ID == b.ID {
		return true
	}
	if pkA := strings.TrimSpace(a.ProviderKey); pkA != "" && pkA == strings.TrimSpace(b.ProviderKey) {
		return true
	}
	if fpA := catalogFingerprint(a.Title, a.Subtitle); fpA != "" && fpA == catalogFingerprint(b.Title, b.Subtitle) {
		return true
	}
	titleA := catalogTitleKey(a.Title)
	titleB := catalogTitleKey(b.Title)
	if titleA == "" || titleA != titleB {
		return false
	}
	artistA, artistB := "", ""
	if a.Subtitle != nil {
		artistA = *a.Subtitle
	}
	if b.Subtitle != nil {
		artistB = *b.Subtitle
	}
	if a.DurationSeconds > 0 && b.DurationSeconds > 0 {
		delta := a.DurationSeconds - b.DurationSeconds
		if delta < 0 {
			delta = -delta
		}
		if delta > 10 {
			return false
		}
		if couldBeSameAct(artistA, artistB) {
			return true
		}
		return delta <= 4
	}
	return couldBeSameAct(artistA, artistB)
}

// catalogFingerprint is the normalized artist+title identity of one record.
//
// Two writes of the same recording agree on it even when the artist credit
// carries a featured act, the title carries an edition suffix, or the two
// sources differ in case, diacritics and punctuation. Empty when there is no
// title to normalize — a record the caller cannot identify must not match
// every other unidentified one.
func catalogFingerprint(title string, subtitle *string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	artist := ""
	if subtitle != nil {
		artist = *subtitle
	}
	return normalizeCatalogName(artist, true) + "|" + normalizeCatalogName(title, false)
}

// normalizeCatalogName folds one name: bracketed credits and edition
// suffixes stripped, diacritics removed, lowercase, letters and digits only.
// A value that normalizes to nothing falls back to its trimmed lowercase
// form so it can never collide with every other empty name.
func normalizeCatalogName(value string, isArtist bool) string {
	stripped := catalogBracketed.ReplaceAllString(value, " ")
	if !isArtist {
		stripped = catalogTitleSuffix.ReplaceAllString(stripped, " ")
	}
	stripped = catalogFeaturedTail.ReplaceAllString(stripped, " ")

	var b strings.Builder
	b.Grow(len(stripped))
	for _, r := range stripped {
		r = foldDiacritic(r)
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if normalized := b.String(); normalized != "" {
		return normalized
	}
	return strings.ToLower(strings.TrimSpace(value))
}

// foldDiacritic maps the Latin-1 accents two sources spell differently onto
// their base letters. The set mirrors the client's own table, so both sides of
// the wire normalize the same way.
func foldDiacritic(r rune) rune {
	switch r {
	case 'À', 'Á', 'Â', 'Ã', 'Ä', 'Å', 'à', 'á', 'â', 'ã', 'ä', 'å':
		return 'a'
	case 'Ò', 'Ó', 'Ô', 'Õ', 'Ö', 'Ø', 'ò', 'ó', 'ô', 'õ', 'ö', 'ø':
		return 'o'
	case 'È', 'É', 'Ê', 'Ë', 'è', 'é', 'ê', 'ë':
		return 'e'
	case 'Ç', 'ç':
		return 'c'
	case 'Ì', 'Í', 'Î', 'Ï', 'ì', 'í', 'î', 'ï':
		return 'i'
	case 'Ù', 'Ú', 'Û', 'Ü', 'ù', 'ú', 'û', 'ü':
		return 'u'
	case 'Ý', 'ý', 'ÿ':
		return 'y'
	case 'Ñ', 'ñ':
		return 'n'
	}
	return r
}
