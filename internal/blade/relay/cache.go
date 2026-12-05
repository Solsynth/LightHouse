package relay

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"srv.solsynth.dev/sosys/blade/logging"
)

const (
	cacheMetaSuffix = ".json"
	cacheDataSuffix = ".data"
	cacheTempPrefix = ".tmp-"
)

var errCacheEntryNotFound = errors.New("relay cache entry not found")

// cacheMetadata is the on-disk index for one cached object. The data lives in
// a sibling file named after the same digest; metadata is JSON so a restart
// can rebuild the LRU without parsing object bytes.
type cacheMetadata struct {
	Key                string    `json:"key"`
	Size               int64     `json:"size"`
	ContentType        string    `json:"contentType"`
	ContentEncoding    string    `json:"contentEncoding"`
	ContentDisposition string    `json:"contentDisposition"`
	ETag               string    `json:"etag"`
	OriginETag         string    `json:"originEtag,omitempty"`
	LastModified       string    `json:"lastModified"`
	StoredAt           time.Time `json:"storedAt"`
	ExpiresAt          time.Time `json:"expiresAt"`
	LastAccess         time.Time `json:"lastAccess"`
}

type cacheEntry struct {
	cacheMetadata
	element *list.Element
}

// diskCache is a byte-budgeted LRU over one data file and one metadata file per
// key. It is safe for concurrent handlers: the map and list are guarded, and
// file writes are atomic renames.
type diskCache struct {
	dir      string
	maxBytes int64

	mu      sync.Mutex
	entries map[string]*cacheEntry
	lru     *list.List
	total   int64
}

// newDiskCache opens or creates dir and rebuilds the index from metadata.
func newDiskCache(dir string, maxBytes int64) (*diskCache, error) {
	if dir == "" {
		return nil, fmt.Errorf("relay files cacheDir is required")
	}
	if maxBytes <= 0 {
		return nil, fmt.Errorf("relay files cacheMaxBytes must be positive")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create relay cache dir: %w", err)
	}
	cache := &diskCache{
		dir:      dir,
		maxBytes: maxBytes,
		entries:  make(map[string]*cacheEntry),
		lru:      list.New(),
	}
	cache.scan()
	return cache, nil
}

// paths returns the data and metadata paths for key.
func (c *diskCache) paths(key string) (string, string) {
	sum := sha256.Sum256([]byte(key))
	digest := hex.EncodeToString(sum[:])
	subdir := filepath.Join(c.dir, digest[:2])
	base := filepath.Join(subdir, digest)
	return base + cacheDataSuffix, base + cacheMetaSuffix
}

// dataPath returns the cached object's data path.
func (c *diskCache) dataPath(key string) string {
	data, _ := c.paths(key)
	return data
}

// keyDigest is the stable ETag fallback for an entry without an origin ETag.
func keyDigest(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// scan rebuilds the index and drops anything a crash left behind: temporary
// files, metadata without data, and data without metadata.
func (c *diskCache) scan() {
	subdirs, err := os.ReadDir(c.dir)
	if err != nil {
		logging.Log.Warn().Err(err).Str("dir", c.dir).Msg("Relay cache scan failed")
		return
	}

	for _, subdir := range subdirs {
		path := filepath.Join(c.dir, subdir.Name())
		if !subdir.IsDir() {
			_ = os.Remove(path)
			continue
		}
		files, err := os.ReadDir(path)
		if err != nil {
			continue
		}
		metadata := make(map[string]bool, len(files))
		data := make(map[string]bool, len(files))
		for _, file := range files {
			name := file.Name()
			if file.IsDir() {
				continue
			}
			if strings.HasPrefix(name, cacheTempPrefix) {
				_ = os.Remove(filepath.Join(path, name))
				continue
			}
			switch {
			case strings.HasSuffix(name, cacheMetaSuffix):
				metadata[strings.TrimSuffix(name, cacheMetaSuffix)] = true
			case strings.HasSuffix(name, cacheDataSuffix):
				data[strings.TrimSuffix(name, cacheDataSuffix)] = true
			default:
				_ = os.Remove(filepath.Join(path, name))
			}
		}
		for base := range data {
			if !metadata[base] {
				_ = os.Remove(filepath.Join(path, base+cacheDataSuffix))
			}
		}
		for base := range metadata {
			metaPath := filepath.Join(path, base+cacheMetaSuffix)
			dataPath := filepath.Join(path, base+cacheDataSuffix)
			if !data[base] {
				_ = os.Remove(metaPath)
				continue
			}
			payload, err := os.ReadFile(metaPath)
			if err != nil {
				_ = os.Remove(metaPath)
				_ = os.Remove(dataPath)
				continue
			}
			var meta cacheMetadata
			if err := json.Unmarshal(payload, &meta); err != nil || strings.TrimSpace(meta.Key) == "" {
				_ = os.Remove(metaPath)
				_ = os.Remove(dataPath)
				continue
			}
			info, err := os.Stat(dataPath)
			if err != nil {
				_ = os.Remove(metaPath)
				continue
			}
			meta.Size = info.Size()
			if meta.LastAccess.IsZero() {
				meta.LastAccess = meta.StoredAt
			}
			c.entries[meta.Key] = &cacheEntry{cacheMetadata: meta}
			c.total += meta.Size
		}
	}

	ordered := make([]*cacheEntry, 0, len(c.entries))
	for _, entry := range c.entries {
		ordered = append(ordered, entry)
	}
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].LastAccess.Before(ordered[j].LastAccess)
	})
	for _, entry := range ordered {
		entry.element = c.lru.PushFront(entry.Key)
	}

	c.mu.Lock()
	c.evictLocked()
	c.mu.Unlock()
}

// stats reports the current byte total and entry count.
func (c *diskCache) stats() (int64, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total, len(c.entries)
}

// get returns a copy of the entry metadata and marks it most recently used.
func (c *diskCache) get(key string) (cacheMetadata, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return cacheMetadata{}, false
	}
	entry.LastAccess = time.Now()
	c.lru.MoveToFront(entry.element)
	return entry.cacheMetadata, true
}

// hasData reports whether the data file behind key still exists.
func (c *diskCache) hasData(key string) bool {
	_, err := os.Stat(c.dataPath(key))
	return err == nil
}

// createTemp opens a temporary file in the key's final directory so the
// commit is a same-filesystem rename.
func (c *diskCache) createTemp(key string) (*os.File, string, error) {
	dataPath, _ := c.paths(key)
	dir := filepath.Dir(dataPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", err
	}
	file, err := os.CreateTemp(dir, cacheTempPrefix+"*")
	if err != nil {
		return nil, "", err
	}
	return file, file.Name(), nil
}

// put installs tempPath as the data for key and writes the metadata. The
// temporary file is removed on any failure.
func (c *diskCache) put(key string, meta cacheMetadata, tempPath string) error {
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tempPath)
		}
	}()

	dataPath, metaPath := c.paths(key)
	if err := os.MkdirAll(filepath.Dir(dataPath), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tempPath, dataPath); err != nil {
		return err
	}
	ok = true

	meta.Key = key
	if meta.StoredAt.IsZero() {
		now := time.Now()
		meta.StoredAt = now
		meta.LastAccess = now
	}
	if meta.LastAccess.IsZero() {
		meta.LastAccess = meta.StoredAt
	}
	if meta.ContentType == "" {
		meta.ContentType = "application/octet-stream"
	}

	if err := c.writeMetadata(metaPath, meta); err != nil {
		_ = os.Remove(dataPath)
		return err
	}

	c.mu.Lock()
	if old, exists := c.entries[key]; exists {
		c.total -= old.Size
		c.lru.Remove(old.element)
	}
	entry := &cacheEntry{cacheMetadata: meta}
	entry.element = c.lru.PushFront(key)
	c.entries[key] = entry
	c.total += meta.Size
	c.evictLocked()
	c.mu.Unlock()
	return nil
}

// refresh extends an entry's lifetime without refetching its bytes.
func (c *diskCache) refresh(key string, expiresAt time.Time) error {
	c.mu.Lock()
	entry, ok := c.entries[key]
	if !ok {
		return errCacheEntryNotFound
	}
	now := time.Now()
	entry.ExpiresAt = expiresAt
	entry.LastAccess = now
	c.lru.MoveToFront(entry.element)
	meta := entry.cacheMetadata
	_, metaPath := c.paths(key)
	c.mu.Unlock()
	return c.writeMetadata(metaPath, meta)
}

// delete removes an entry and its files.
func (c *diskCache) delete(key string) {
	c.mu.Lock()
	entry, ok := c.entries[key]
	if ok {
		c.total -= entry.Size
		delete(c.entries, key)
		c.lru.Remove(entry.element)
	}
	c.mu.Unlock()
	if !ok {
		return
	}
	dataPath, metaPath := c.paths(key)
	_ = os.Remove(dataPath)
	_ = os.Remove(metaPath)
}

// evictLocked drops least-recently-used entries until the byte budget holds.
// The caller holds c.mu.
func (c *diskCache) evictLocked() {
	for c.total > c.maxBytes {
		oldest := c.lru.Back()
		if oldest == nil {
			return
		}
		key, _ := oldest.Value.(string)
		entry := c.entries[key]
		if entry == nil {
			c.lru.Remove(oldest)
			continue
		}
		c.total -= entry.Size
		delete(c.entries, key)
		c.lru.Remove(oldest)
		dataPath, metaPath := c.paths(key)
		_ = os.Remove(dataPath)
		_ = os.Remove(metaPath)
	}
}

// writeMetadata writes meta atomically.
func (c *diskCache) writeMetadata(path string, meta cacheMetadata) error {
	payload, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	temp := path + cacheTempPrefix
	if err := os.WriteFile(temp, payload, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}
