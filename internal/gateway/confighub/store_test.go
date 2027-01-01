package confighub

import (
	"context"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"srv.solsynth.dev/sosys/gateway/config"
)

func newTestStore(t *testing.T, entries map[string]config.EntryConfig) *Store {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store := NewStore(client, "blade:confighub", entries)
	// Deterministic secrets: each resolve yields a fresh pseudo-random block.
	counter := 0
	store.generate = func(n int) ([]byte, error) {
		counter++
		out := make([]byte, n)
		for i := range out {
			out[i] = byte(counter*7 + i)
		}
		return out, nil
	}
	store.now = func() time.Time { return time.UnixMilli(1730000000000) }
	return store
}

func TestStore_GeneratesSecretOnceAndIsStable(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"edgeWorker.secret": {Secret: true},
	})
	ctx := context.Background()

	first, err := store.Resolve(ctx, []string{"edgeWorker.secret"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if first[0].Secret != true || first[0].Value == "" {
		t.Fatalf("entry = %+v, want a secret value", first[0])
	}
	if first[0].UpdatedAtMs != 1730000000000 {
		t.Fatalf("UpdatedAtMs = %d", first[0].UpdatedAtMs)
	}

	second, err := store.Resolve(ctx, []string{"edgeWorker.secret"})
	if err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if first[0].Value != second[0].Value {
		t.Fatalf("secret not stable: %q vs %q", first[0].Value, second[0].Value)
	}
}

func TestStore_GeneratedSecretIs32BytesHex(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"mediaProxy.signingKey": {Secret: true},
	})
	first, err := store.Resolve(context.Background(), []string{"mediaProxy.signingKey"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	decoded, err := hex.DecodeString(first[0].Value)
	if err != nil {
		t.Fatalf("secret is not hex: %v", err)
	}
	if len(decoded) != generatedSecretBytes {
		t.Fatalf("secret = %d bytes, want %d", len(decoded), generatedSecretBytes)
	}
}

func TestStore_PinnedValueBeatsGeneration(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"edgeWorker.secret": {Secret: true, Value: "pinned-key"},
	})
	entries, err := store.Resolve(context.Background(), []string{"edgeWorker.secret"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if entries[0].Value != "pinned-key" {
		t.Fatalf("value = %q, want the pinned key", entries[0].Value)
	}
}

func TestStore_UnknownNameFailsTheWholeCall(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"edgeWorker.secret": {Secret: true},
	})
	_, err := store.Resolve(context.Background(), []string{"edgeWorker.secret", "typo.name"})
	if err == nil || !strings.Contains(err.Error(), `unknown entry "typo.name"`) {
		t.Fatalf("err = %v, want an unknown-entry failure", err)
	}
	// A later resolve of the good name must still succeed and be stable —
	// the failure never leaves the caller with a half-answered set.
	_, err = store.Resolve(context.Background(), []string{"edgeWorker.secret"})
	if err != nil {
		t.Fatalf("retry after failure: %v", err)
	}
}

func TestStore_DuplicateNamesResolveOnce(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"edgeWorker.secret": {Secret: true},
	})
	entries, err := store.Resolve(context.Background(), []string{"edgeWorker.secret", "edgeWorker.secret"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
}

func TestStore_RaceGenerationConvergesOnWinner(t *testing.T) {
	// Two stores over one Redis resolve the same fresh secret concurrently.
	// The winner's SETNX value must become both callers' answer.
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	declared := map[string]config.EntryConfig{"edgeWorker.secret": {Secret: true}}
	left := NewStore(client, "blade:confighub", declared)
	right := NewStore(client, "blade:confighub", declared)
	left.generate = func(n int) ([]byte, error) { return []byte(strings.Repeat("a", n)), nil }
	right.generate = func(n int) ([]byte, error) { return []byte(strings.Repeat("b", n)), nil }

	ctx := context.Background()
	done := make(chan []Entry, 2)
	for _, store := range []*Store{left, right} {
		go func(s *Store) {
			entries, err := s.Resolve(ctx, []string{"edgeWorker.secret"})
			if err != nil {
				t.Errorf("resolve: %v", err)
				done <- nil
				return
			}
			done <- entries
		}(store)
	}
	first, second := <-done, <-done
	if first[0].Value != second[0].Value {
		t.Fatalf("racing resolves diverged: %q vs %q", first[0].Value, second[0].Value)
	}
	decoded, err := hex.DecodeString(first[0].Value)
	if err != nil {
		t.Fatalf("winner secret is not hex: %v", err)
	}
	if len(decoded) != generatedSecretBytes {
		t.Fatalf("winner secret = %d bytes, want %d", len(decoded), generatedSecretBytes)
	}
	if decoded[0] != 'a' && decoded[0] != 'b' {
		t.Fatalf("winner secret came from neither racer: %x", decoded[0])
	}
}

func TestStore_SetRewritesValue(t *testing.T) {
	store := newTestStore(t, map[string]config.EntryConfig{
		"edgeWorker.target": {Value: "https://old.example.com"},
	})
	ctx := context.Background()
	if err := store.Set(ctx, "edgeWorker.target", "https://new.example.com"); err != nil {
		t.Fatalf("set: %v", err)
	}
	entries, err := store.Resolve(ctx, []string{"edgeWorker.target"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if entries[0].Value != "https://new.example.com" {
		t.Fatalf("value = %q, want the rewritten one", entries[0].Value)
	}
	if err := store.Set(ctx, "edgeWorker.target", ""); err == nil {
		t.Fatalf("empty Set must fail")
	}
	if err := store.Set(ctx, "unknown", "x"); err == nil {
		t.Fatalf("Set of an unknown entry must fail")
	}
}
