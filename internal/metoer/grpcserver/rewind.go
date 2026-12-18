package grpcserver

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/metoer/store"
)

// rewindService answers DyRewindService with the account's notification
// activity for one year. Pulsar's yearly rewind aggregation calls it; Metoer
// keeps no rewind documents of its own.
type rewindService struct {
	gen.UnimplementedDyRewindServiceServer
	d Deps
}

// rewindWindow mirrors the fleet rewind aggregation window:
// [year-1-12-26, year-12-26) in UTC.
func rewindWindow(year int) (time.Time, time.Time) {
	return time.Date(year-1, time.December, 26, 0, 0, 0, 0, time.UTC),
		time.Date(year, time.December, 26, 0, 0, 0, 0, time.UTC)
}

// GetRewindEvent builds the account's Metoer highlights for one year.
func (s *rewindService) GetRewindEvent(ctx context.Context, req *gen.DyRequestRewindEvent) (*gen.DyRewindEvent, error) {
	const serviceID = "metoer"
	accountIDStr := strings.TrimSpace(req.GetAccountId())
	if accountIDStr == "" {
		return &gen.DyRewindEvent{ServiceId: serviceID}, nil
	}
	accountID, err := uuid.Parse(accountIDStr)
	if err != nil {
		return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: serviceID}, nil
	}
	if s.d.Store == nil {
		return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: serviceID, Data: []byte("{}")}, nil
	}

	start, end := rewindWindow(int(req.GetYear()))
	stats, err := notificationStats(ctx, s.d.Store, accountID, start, end)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(stats)
	if err != nil {
		return nil, err
	}
	return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: serviceID, Data: raw}, nil
}

// notificationStats counts the year's notifications and finds the loudest
// topic, straight from the notifications table.
func notificationStats(ctx context.Context, st *store.Store, accountID uuid.UUID, start, end time.Time) (map[string]any, error) {
	stats := map[string]any{"total_count": int64(0), "unread_count": int64(0), "top_topic": nil}

	var total, unread int64
	err := st.DB.WithContext(ctx).Model(&store.NotificationEntity{}).
		Where("account_id = ? AND created_at >= ? AND created_at < ?", accountID, start, end).
		Count(&total).Error
	if err != nil {
		return nil, err
	}
	if total == 0 {
		return stats, nil
	}
	err = st.DB.WithContext(ctx).Model(&store.NotificationEntity{}).
		Where("account_id = ? AND created_at >= ? AND created_at < ? AND viewed_at IS NULL", accountID, start, end).
		Count(&unread).Error
	if err != nil {
		return nil, err
	}

	type topicRow struct {
		Topic string `gorm:"column:topic"`
		Count int64  `gorm:"column:count"`
	}
	var topics []topicRow
	err = st.DB.WithContext(ctx).Model(&store.NotificationEntity{}).
		Select("topic, count(*) AS count").
		Where("account_id = ? AND created_at >= ? AND created_at < ?", accountID, start, end).
		Group("topic").Order("count DESC, topic ASC").Limit(6).
		Scan(&topics).Error
	if err != nil {
		return nil, err
	}

	stats["total_count"] = total
	stats["unread_count"] = unread
	if len(topics) > 0 {
		stats["top_topic"] = topics[0].Topic
		topList := make([]map[string]any, 0, len(topics))
		for _, item := range topics {
			topList = append(topList, map[string]any{
				"topic": item.Topic,
				"count": item.Count,
			})
		}
		stats["top_topics"] = topList
	}
	return stats, nil
}
