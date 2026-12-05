package relay

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeCacheEntry(t *testing.T, cache *diskCache, key, body string) cacheMetadata {
	t.Helper()
	file, tempPath, err := cache.createTemp(key)
	if err != nil {
		t.Fatalf("createTemp(%s): %v", key, err)
	}
	if _, err := file.WriteString(body); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close temp: %v", err)
	}
	now := time.Now()
	meta := cacheMetadata{
		Key:         key,
		Size:        int64(len(body)),
		ContentType: "text/plain",
		StoredAt:    now,
		ExpiresAt:   now.Add(time.Hour),
		LastAccess:  now,
	}
	if err := cache.put(key, meta, tempPath); err != nil {
		t.Fatalf("put(%s): %v", key, err)
	}
	return meta
}

func TestDiskCacheRebuildsAfterRestartAndDropsOrphans(t *testing.T) {
	dir := t.TempDir()
	cache, err := newDiskCache(dir, 1<<20)
	if err != nil {
		t.Fatalf("newDiskCache() error = %v", err)
	}
	writeCacheEntry(t, cache, "kept", "abc")

	// Leave one orphan data file and one interrupted temp file behind.
	dataPath, _ := cache.paths("orphan")
	if err := os.MkdirAll(filepath.Dir(dataPath), 0o755); err != nil {
		t.Fatalf("mkdir orphan dir: %v", err)
	}
	if err := os.WriteFile(dataPath, []byte("x"), 0o644); err != nil {
		t.Fatalf("write orphan: %v", err)
	}
	tempPath := filepath.Join(filepath.Dir(dataPath), cacheTempPrefix+"junk")
	if err := os.WriteFile(tempPath, []byte("x"), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}

	reopened, err := newDiskCache(dir, 1<<20)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if _, ok := reopened.get("kept"); !ok {
		t.Fatal("a completed entry must survive a restart")
	}
	if !reopened.hasData("kept") {
		t.Fatal("the completed entry's data file must survive")
	}
	if _, err := os.Stat(dataPath); !os.IsNotExist(err) {
		t.Fatalf("orphan data file still exists (err=%v)", err)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temporary file still exists (err=%v)", err)
	}
}

func TestDiskCacheEvictsLeastRecentlyUsed(t *testing.T) {
	cache, err := newDiskCache(t.TempDir(), 4)
	if err != nil {
		t.Fatalf("newDiskCache() error = %v", err)
	}
	writeCacheEntry(t, cache, "first", "aaa")
	writeCacheEntry(t, cache, "second", "bbb")

	if _, ok := cache.get("first"); ok {
		t.Fatal("the least recently used entry must be evicted first")
	}
	if _, ok := cache.get("second"); !ok {
		t.Fatal("the newest entry must remain")
	}
}

func TestDiskCacheRefreshExtendsExpiry(t *testing.T) {
	cache, err := newDiskCache(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatalf("newDiskCache() error = %v", err)
	}
	writeCacheEntry(t, cache, "key", "body")

	expires := time.Now().Add(2 * time.Hour)
	if err := cache.refresh("key", expires); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	entry, ok := cache.get("key")
	if !ok {
		t.Fatal("refresh must keep the entry")
	}
	if !entry.ExpiresAt.Equal(expires) {
		t.Fatalf("expiry = %v, want %v", entry.ExpiresAt, expires)
	}
}
