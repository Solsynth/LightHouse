package wsgateway

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// AppListenerPresenceStore tracks which custom apps are currently listening
// to the realtime gateway, so any replica can answer "which apps of mine are
// online" for a set of accounts. Redis hashes do not expire per field, so
// every record carries its own expiry and stale entries are filtered on read.
type AppListenerPresenceStore interface {
	// key identifies one stream of the app, so an app holding several SSE
	// streams stays visible until its last stream closes.
	RegisterAppListener(ctx context.Context, namespace, key string, record AppListenerRecord, ttl time.Duration) error
	RemoveAppListener(ctx context.Context, namespace, key string) error
	// ActiveAppListeners returns the currently listening apps of the namespace,
	// optionally restricted to listeners following at least one of accountIDs.
	ActiveAppListeners(ctx context.Context, namespace string, accountIDs []string) ([]AppListenerRecord, error)
}

// AppListenerRecord is one listening custom app.
type AppListenerRecord struct {
	AppID     string   `json:"appId"`
	AccountID string   `json:"accountId,omitempty"`
	Accounts  []string `json:"accounts"`
	Since     string   `json:"since,omitempty"`
	ExpiresAt int64    `json:"expiresAt"`
}

type RedisAppListenerStore struct {
	client *redis.Client
	prefix string
}

func NewRedisAppListenerStore(client *redis.Client, prefix string) *RedisAppListenerStore {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "ws:presence"
	}
	return &RedisAppListenerStore{client: client, prefix: prefix}
}

func (p *RedisAppListenerStore) listenersKey(namespace string) string {
	return p.prefix + ":ns:" + namespace + ":realtime-apps"
}

func (p *RedisAppListenerStore) RegisterAppListener(ctx context.Context, namespace, key string, record AppListenerRecord, ttl time.Duration) error {
	if p == nil || p.client == nil || key == "" || record.AppID == "" || ttl <= 0 {
		return nil
	}
	record.ExpiresAt = time.Now().Add(ttl).Unix()
	body, err := json.Marshal(record)
	if err != nil {
		return err
	}
	hashKey := p.listenersKey(namespace)
	pipe := p.client.TxPipeline()
	pipe.HSet(ctx, hashKey, key, body)
	// The hash lives a little longer than any single record so a restart
	// cannot leave an orphan key pinned forever.
	pipe.Expire(ctx, hashKey, ttl*2)
	_, err = pipe.Exec(ctx)
	return err
}

func (p *RedisAppListenerStore) RemoveAppListener(ctx context.Context, namespace, key string) error {
	if p == nil || p.client == nil || key == "" {
		return nil
	}
	return p.client.HDel(ctx, p.listenersKey(namespace), key).Err()
}

func (p *RedisAppListenerStore) ActiveAppListeners(ctx context.Context, namespace string, accountIDs []string) ([]AppListenerRecord, error) {
	if p == nil || p.client == nil {
		return nil, nil
	}
	raw, err := p.client.HGetAll(ctx, p.listenersKey(namespace)).Result()
	if err != nil {
		return nil, err
	}

	wanted := make(map[string]struct{}, len(accountIDs))
	for _, id := range uniqueTrimmedStrings(accountIDs) {
		wanted[id] = struct{}{}
	}

	now := time.Now().Unix()
	merged := make(map[string]*AppListenerRecord, len(raw))
	for _, body := range raw {
		var record AppListenerRecord
		if err := json.Unmarshal([]byte(body), &record); err != nil || record.AppID == "" {
			continue
		}
		if record.ExpiresAt > 0 && record.ExpiresAt <= now {
			continue
		}
		existing, ok := merged[record.AppID]
		if !ok {
			copyRecord := record
			copyRecord.Accounts = uniqueTrimmedStrings(record.Accounts)
			merged[record.AppID] = &copyRecord
			continue
		}
		existing.Accounts = uniqueTrimmedStrings(append(existing.Accounts, record.Accounts...))
		if record.Since != "" && (existing.Since == "" || record.Since < existing.Since) {
			existing.Since = record.Since
		}
	}

	records := make([]AppListenerRecord, 0, len(merged))
	for _, record := range merged {
		if len(wanted) > 0 {
			matched := false
			for _, id := range record.Accounts {
				if _, ok := wanted[id]; ok {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		records = append(records, *record)
	}

	sort.Slice(records, func(i, j int) bool { return records[i].AppID < records[j].AppID })
	return records, nil
}
