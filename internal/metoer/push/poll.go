package push

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/metoer/model"
)

// marshalNotificationPacket mirrors
// InfraObjectCoder.ConvertObjectToByteString(notification): snake_case JSON
// with nulls included and RFC3339 instants (the packet data inside
// DyWebSocketPacket). Meta keys are NOT snake-cased here (the coder sets no
// DictionaryKeyPolicy).
func marshalNotificationPacket(n *model.Notification) []byte {
	data, err := json.Marshal(n)
	if err != nil {
		return []byte{}
	}
	return data
}

// PollNotifications merges the ephemeral replay buffer with saved DB
// notifications, deduplicated by id (newest copy wins), ordered created_at
// DESC, optionally filtered by since (strictly after), with offset/take
// applied. Unlike the inbox list endpoint, polling never marks notifications
// as viewed and never drains the replay buffer (so multiple devices can poll
// independently).
func (s *Service) PollNotifications(ctx context.Context, accountID uuid.UUID, offset, take int, appId string, since *time.Time) ([]*model.Notification, int, error) {
	s.streams.MarkActive(accountID)

	resolvedApp := s.ResolveAppId(appId, true)
	defaultApp := s.GetDefaultAppId()

	rawReplay, err := s.replay.GetNotifications(ctx, accountID)
	if err != nil {
		return nil, 0, err
	}
	replayNotifications := make([]model.Notification, 0, len(rawReplay))
	replayIds := make([]uuid.UUID, 0, len(rawReplay))
	replaySet := map[uuid.UUID]struct{}{}
	for _, n := range rawReplay {
		if !matchesAppScope(n.AppIdValue(), resolvedApp, defaultApp) {
			continue
		}
		if since != nil && !n.CreatedAt.Time().After(*since) {
			continue
		}
		replayNotifications = append(replayNotifications, n)
		if _, ok := replaySet[n.Id]; !ok {
			replaySet[n.Id] = struct{}{}
			replayIds = append(replayIds, n.Id)
		}
	}

	dbNotifications, dbTotalCount, duplicateCount, err := s.st.ListNotificationsWithReplay(
		ctx, accountID, &resolvedApp, new(defaultApp), offset, take, len(replayNotifications), replayIds, since)
	if err != nil {
		return nil, 0, err
	}

	merged := map[uuid.UUID]*model.Notification{}
	for i := range replayNotifications {
		merged[replayNotifications[i].Id] = &replayNotifications[i]
	}
	for _, n := range dbNotifications {
		if since != nil && !n.CreatedAt.Time().After(*since) {
			continue
		}
		if existing, ok := merged[n.Id]; !ok || n.CreatedAt.Time().After(existing.CreatedAt.Time()) {
			merged[n.Id] = n
		}
	}

	ordered := make([]*model.Notification, 0, len(merged))
	for _, n := range merged {
		ordered = append(ordered, n)
	}
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].CreatedAt.Time().After(ordered[j].CreatedAt.Time())
	})

	if offset < 0 {
		offset = 0
	}
	if take <= 0 {
		take = 20
	}
	if offset > len(ordered) {
		offset = len(ordered)
	}
	end := offset + take
	if end > len(ordered) {
		end = len(ordered)
	}
	page := ordered[offset:end]

	return page, dbTotalCount + len(replayNotifications) - duplicateCount, nil
}

// SaveNotification mirrors PushService.SaveNotification(SnNotification).
func (s *Service) SaveNotification(ctx context.Context, n *model.Notification) error {
	return s.st.SaveNotification(ctx, n)
}

// SaveNotificationBatch mirrors PushService.SaveNotification(SnNotification,
// List<Guid> accounts): inserts one copy per account, copying the
// notification's display fields and timestamps (fresh ids).
func (s *Service) SaveNotificationBatch(ctx context.Context, n *model.Notification, accounts []uuid.UUID) error {
	var rows []*model.Notification
	for _, account := range accounts {
		rows = append(rows, &model.Notification{
			ModelBase: model.ModelBase{Id: uuid.New(), CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt},
			Topic:     n.Topic,
			Content:   n.Content,
			Title:     n.Title,
			Subtitle:  n.Subtitle,
			Meta:      n.Meta,
			Priority:  n.Priority,
			AccountId: account,
		})
	}
	return s.st.BatchInsertNotifications(ctx, rows)
}
