package push

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"src.solsynth.dev/sosys/lighthouse/shared/pkg/cache"

	"src.solsynth.dev/sosys/metoer/model"
)

// NotificationReplayBuffer stores recent non-savable notifications in Redis so
// polling and reconnecting SSE clients do not miss ephemeral pushes (such as
// chat messages) when native push providers (FCM/APNs) are not registered.
type NotificationReplayBuffer struct {
	cache cache.CacheService
}

const (
	maxReplayNotifications = 100
	replayTtl              = 24 * time.Hour
	replayLockExpiry       = 10 * time.Second
	replayLockWait         = 2 * time.Second
	replayLockRetry        = 100 * time.Millisecond
)

// NewNotificationReplayBuffer builds the buffer over the shared cache service.
func NewNotificationReplayBuffer(c cache.CacheService) *NotificationReplayBuffer {
	return &NotificationReplayBuffer{cache: c}
}

func replayCacheKey(accountID uuid.UUID) string {
	return "ring:notifications:replay:" + accountID.String()
}

// GetNotifications loads the replay list (empty when absent).
func (b *NotificationReplayBuffer) GetNotifications(ctx context.Context, accountID uuid.UUID) ([]model.Notification, error) {
	if b == nil || b.cache == nil {
		return nil, nil
	}
	var notifications []model.Notification
	found, err := b.cache.GetData(ctx, replayCacheKey(accountID), &notifications, "")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return notifications, nil
}

// AppendNotification adds a notification under the lock, deduplicating by
// id, ordering created_at DESC and capping at maxReplayNotifications.
func (b *NotificationReplayBuffer) AppendNotification(ctx context.Context, n *model.Notification) error {
	if b == nil || b.cache == nil {
		return nil
	}
	accountID := n.AccountId
	_, err := b.cache.ExecuteWithLock(ctx, replayCacheKey(accountID), replayLockExpiry, replayLockWait, replayLockRetry, func(ctx context.Context) error {
		notifications, err := b.GetNotifications(ctx, accountID)
		if err != nil {
			return err
		}
		filtered := notifications[:0]
		for _, item := range notifications {
			if item.Id != n.Id {
				filtered = append(filtered, item)
			}
		}
		filtered = append(filtered, *n)
		sort.Slice(filtered, func(i, j int) bool {
			return filtered[i].CreatedAt.Time().After(filtered[j].CreatedAt.Time())
		})
		if len(filtered) > maxReplayNotifications {
			filtered = filtered[:maxReplayNotifications]
		}
		return b.cache.SetData(ctx, replayCacheKey(accountID), filtered, "List`1", replayTtl)
	})
	return err
}
