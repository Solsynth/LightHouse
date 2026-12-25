package risk

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const redisRiskPrefix = "blade:risk:"

func bucketKey(key string) string { return redisRiskPrefix + "bucket:" + key }
func graceKey(key string) string  { return redisRiskPrefix + "grace:" + key }
func usedKey(jti string) string   { return redisRiskPrefix + "used:" + jti }

// RedisStore keeps risk-counting state in the shared Redis so every Blade
// replica sees the same bucket and grace window.
type RedisStore struct {
	client *redis.Client
}

// NewRedisStore wraps an existing Redis client.
func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{client: client}
}

// takeScript implements a token bucket atomically:
//
//	KEYS[1] bucket hash (tokens, ts)
//	ARGV[1] capacity, ARGV[2] refill per millisecond, ARGV[3] now ms,
//	ARGV[4] ttl seconds
var takeScript = redis.NewScript(`
local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local refill = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local ttl = tonumber(ARGV[4])
local data = redis.call('HMGET', key, 'tokens', 'ts')
local tokens = tonumber(data[1])
local ts = tonumber(data[2])
if tokens == nil or ts == nil then
  tokens = capacity
  ts = now
end
local elapsed = now - ts
if elapsed < 0 then elapsed = 0 end
tokens = tokens + elapsed * refill
if tokens > capacity then tokens = capacity end
local allowed = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
end
redis.call('HSET', key, 'tokens', tostring(tokens), 'ts', tostring(now))
if ttl < 1 then ttl = 1 end
redis.call('EXPIRE', key, ttl)
return allowed
`)

// Take consumes one token from the bucket when available.
func (s *RedisStore) Take(ctx context.Context, key string, capacity, refillPerMs float64, ttl time.Duration, now time.Time) (bool, error) {
	seconds := int64(ttl / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	res, err := takeScript.Run(ctx, s.client, []string{bucketKey(key)}, capacity, refillPerMs, now.UnixMilli(), seconds).Int()
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

// InGrace reports whether key has an active captcha grace window.
func (s *RedisStore) InGrace(ctx context.Context, key string, _ time.Time) (bool, error) {
	n, err := s.client.Exists(ctx, graceKey(key)).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// GrantGrace opens a captcha grace window for key.
func (s *RedisStore) GrantGrace(ctx context.Context, key string, ttl time.Duration, _ time.Time) error {
	if ttl < time.Second {
		ttl = time.Second
	}
	return s.client.Set(ctx, graceKey(key), "1", ttl).Err()
}

// ResetBucket clears the token bucket so the client leaves grace with a fresh
// allowance.
func (s *RedisStore) ResetBucket(ctx context.Context, key string) error {
	return s.client.Del(ctx, bucketKey(key)).Err()
}

// MarkCaptchaUsed records that a captcha token jti has been exchanged for a
// grace window; it returns true only on the first use.
func (s *RedisStore) MarkCaptchaUsed(ctx context.Context, jti string, ttl time.Duration, _ time.Time) (bool, error) {
	if ttl < time.Second {
		ttl = time.Second
	}
	return s.client.SetNX(ctx, usedKey(jti), "1", ttl).Result()
}

type memoryBucket struct {
	tokens float64
	last   time.Time
}

// MemoryStore is a single-process implementation used when Redis is absent and
// by tests.
type MemoryStore struct {
	mu      sync.Mutex
	buckets map[string]memoryBucket
	grace   map[string]time.Time
	used    map[string]time.Time
}

// NewMemoryStore builds an empty in-memory risk store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		buckets: make(map[string]memoryBucket),
		grace:   make(map[string]time.Time),
		used:    make(map[string]time.Time),
	}
}

// Take consumes one token from the in-memory bucket when available.
func (m *MemoryStore) Take(_ context.Context, key string, capacity, refillPerMs float64, _ time.Duration, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.buckets[key]
	if !ok {
		entry = memoryBucket{tokens: capacity, last: now}
	}
	elapsed := now.Sub(entry.last).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	entry.tokens += float64(elapsed) * refillPerMs
	if entry.tokens > capacity {
		entry.tokens = capacity
	}
	allowed := false
	if entry.tokens >= 1 {
		entry.tokens--
		allowed = true
	}
	entry.last = now
	m.buckets[key] = entry
	return allowed, nil
}

// InGrace reports whether key has an active captcha grace window.
func (m *MemoryStore) InGrace(_ context.Context, key string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	expires, ok := m.grace[key]
	if !ok {
		return false, nil
	}
	if !expires.After(now) {
		delete(m.grace, key)
		return false, nil
	}
	return true, nil
}

// GrantGrace opens a captcha grace window for key.
func (m *MemoryStore) GrantGrace(_ context.Context, key string, ttl time.Duration, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grace[key] = now.Add(ttl)
	return nil
}

// ResetBucket clears the bucket for key.
func (m *MemoryStore) ResetBucket(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.buckets, key)
	return nil
}

// MarkCaptchaUsed records a captcha token jti as consumed, returning true only
// on the first call while unexpired.
func (m *MemoryStore) MarkCaptchaUsed(_ context.Context, jti string, ttl time.Duration, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if expires, ok := m.used[jti]; ok && expires.After(now) {
		return false, nil
	}
	m.used[jti] = now.Add(ttl)
	return true, nil
}
