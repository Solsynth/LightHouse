// Package confighub is Blade's cross-service configuration and secret center.
// Long-lived services resolve named entries over DyConfigHubService at boot
// instead of every deployment pasting the same HMAC keys and endpoint URLs
// into several config files. Values persist in Redis under the hub's prefix,
// so every caller of a name converges on one value for the lifetime of the
// deployment.
//
// Entries must be declared in Blade's [configHub] section: the declaration is
// what makes a name resolvable, and it says whether an unset value is
// auto-generated. Secret entries generate a 32-byte hex key on first resolve;
// factual entries must carry their value in Blade's config. Nothing expires:
// rotation is a deliberate rewrite, not an implicit TTL.
package confighub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"srv.solsynth.dev/sosys/gateway/config"
)

// Entry is one resolved value handed to callers.
type Entry struct {
	Name        string
	Value       string
	Secret      bool
	UpdatedAtMs int64
}

// storedValue is the Redis payload under one entry key.
type storedValue struct {
	Value       string `json:"value"`
	Secret      bool   `json:"secret"`
	UpdatedAtMs int64  `json:"updatedAtMs"`
}

// generatedSecretBytes is the entropy of an auto-generated secret. 32 bytes
// (256 bits) matches the mediaproxy signing-key floor and the edge worker's
// HMAC key expectations.
const generatedSecretBytes = 32

// Store is the Redis-backed entry registry.
type Store struct {
	client  *redis.Client
	prefix  string
	entries map[string]config.EntryConfig
	now     func() time.Time
	// generate returns fresh random bytes; a seam so tests are deterministic.
	generate func(n int) ([]byte, error)
}

// NewStore builds the store over client. entries is the [configHub.entries]
// declaration: a name absent from it is unresolvable.
func NewStore(client *redis.Client, prefix string, entries map[string]config.EntryConfig) *Store {
	return &Store{
		client:  client,
		prefix:  prefix,
		entries: entries,
		now:     time.Now,
		generate: func(n int) ([]byte, error) {
			out := make([]byte, n)
			if _, err := rand.Read(out); err != nil {
				return nil, err
			}
			return out, nil
		},
	}
}

// Resolve returns every requested name. Unknown names fail the whole call so
// a typo on the caller's side cannot silently configure an empty value.
func (s *Store) Resolve(ctx context.Context, names []string) ([]Entry, error) {
	seen := make(map[string]bool, len(names))
	ordered := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("entry name must not be empty")
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		ordered = append(ordered, name)
	}

	resolved := make([]Entry, 0, len(ordered))
	for _, name := range ordered {
		declared, ok := s.entries[name]
		if !ok {
			return nil, fmt.Errorf("unknown entry %q", name)
		}
		entry, err := s.resolveOne(ctx, name, declared)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, entry)
	}
	return resolved, nil
}

// resolveOne reads one entry, materializing it from its declaration on the
// first resolve. The Redis read and the SETNX both take the name key, so a
// concurrent boot racing the generation re-reads the winner's value.
func (s *Store) resolveOne(ctx context.Context, name string, declared config.EntryConfig) (Entry, error) {
	key := s.key(name)
	raw, err := s.client.Get(ctx, key).Result()
	if err == nil {
		var stored storedValue
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return Entry{}, fmt.Errorf("entry %q: corrupt stored value: %w", name, err)
		}
		return Entry{Name: name, Value: stored.Value, Secret: stored.Secret, UpdatedAtMs: stored.UpdatedAtMs}, nil
	}
	if err != redis.Nil {
		return Entry{}, fmt.Errorf("entry %q: read: %w", name, err)
	}

	value := declared.Value
	if declared.Secret && value == "" {
		seed, err := s.generate(generatedSecretBytes)
		if err != nil {
			return Entry{}, fmt.Errorf("entry %q: generate secret: %w", name, err)
		}
		value = hex.EncodeToString(seed)
	}

	now := s.now().UnixMilli()
	stored := storedValue{Value: value, Secret: declared.Secret, UpdatedAtMs: now}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return Entry{}, fmt.Errorf("entry %q: encode: %w", name, err)
	}
	// SETNX is the race gate: two boots resolving a fresh secret converge on
	// the first writer's value instead of each keeping their own.
	ok, err := s.client.SetNX(ctx, key, encoded, 0).Result()
	if err != nil {
		return Entry{}, fmt.Errorf("entry %q: write: %w", name, err)
	}
	if ok {
		return Entry{Name: name, Value: value, Secret: declared.Secret, UpdatedAtMs: now}, nil
	}
	raw, err = s.client.Get(ctx, key).Result()
	if err != nil {
		return Entry{}, fmt.Errorf("entry %q: read after race: %w", name, err)
	}
	var winner storedValue
	if err := json.Unmarshal([]byte(raw), &winner); err != nil {
		return Entry{}, fmt.Errorf("entry %q: corrupt stored value: %w", name, err)
	}
	return Entry{Name: name, Value: winner.Value, Secret: winner.Secret, UpdatedAtMs: winner.UpdatedAtMs}, nil
}

// Set rewrites one entry's value. Rotation is explicit: the next resolve
// hands out the new value, while callers that resolved earlier keep using
// what they booted with.
func (s *Store) Set(ctx context.Context, name, value string) error {
	declared, ok := s.entries[name]
	if !ok {
		return fmt.Errorf("unknown entry %q", name)
	}
	if value == "" {
		return fmt.Errorf("entry %q: value must not be empty", name)
	}
	encoded, err := json.Marshal(storedValue{Value: value, Secret: declared.Secret, UpdatedAtMs: s.now().UnixMilli()})
	if err != nil {
		return fmt.Errorf("entry %q: encode: %w", name, err)
	}
	if err := s.client.Set(ctx, s.key(name), encoded, 0).Err(); err != nil {
		return fmt.Errorf("entry %q: write: %w", name, err)
	}
	return nil
}

func (s *Store) key(name string) string {
	return s.prefix + ":" + name
}
