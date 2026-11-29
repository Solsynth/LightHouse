package lyrics

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// Cache lifetimes. Lyrics change rarely, so one LRCLIB lookup can answer
// every device for a day; a free-text search is a less exact question and is
// kept for an hour. A translation is deterministic enough to keep for a week,
// which is what makes replaying a song cost no AI request at all.
const (
	lrclibLookupCacheTTL = 24 * time.Hour
	lrclibSearchCacheTTL = time.Hour
	translationCacheTTL  = 7 * 24 * time.Hour
)

// cacheKey hashes its parts into one bounded key. The parts are separated by
// NUL so two different splits of the same concatenation cannot collide.
func cacheKey(prefix string, parts ...string) string {
	digest := sha256.New()
	for _, part := range parts {
		_, _ = digest.Write([]byte(part))
		_, _ = digest.Write([]byte{0})
	}
	return prefix + hex.EncodeToString(digest.Sum(nil))
}

// cacheGet reads one value, treating an unavailable cache as a miss. Caching
// is an optimisation: a Redis outage must not turn lyrics or translations into
// errors.
func (i *instance) cacheGet(ctx context.Context, key string, dest any) bool {
	if i.core == nil || i.core.Redis == nil {
		return false
	}
	found, err := i.core.Redis.Get(ctx, key, dest)
	if err != nil {
		if i.log != nil {
			i.log.Warn("lyrics cache read failed", "key", key, "error", err)
		}
		return false
	}
	return found
}

// cacheSet writes one value and ignores failures for the same reason.
func (i *instance) cacheSet(ctx context.Context, key string, value any, ttl time.Duration) {
	if i.core == nil || i.core.Redis == nil {
		return
	}
	if err := i.core.Redis.Set(ctx, key, value, ttl); err != nil && i.log != nil {
		i.log.Warn("lyrics cache write failed", "key", key, "error", err)
	}
}
