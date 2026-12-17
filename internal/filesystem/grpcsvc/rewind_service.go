package grpcsvc

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/filesystem/database"
)

// rewindService answers DyRewindService with the account's upload activity
// for one year. Pulsar's yearly rewind aggregation calls it; DysonFS keeps no
// rewind documents of its own.
type rewindService struct {
	gen.UnimplementedDyRewindServiceServer
	db *database.DB
}

// rewindWindow mirrors the fleet rewind aggregation window:
// [year-1-12-26, year-12-26) in UTC.
func rewindWindow(year int) (time.Time, time.Time) {
	return time.Date(year-1, time.December, 26, 0, 0, 0, 0, time.UTC),
		time.Date(year, time.December, 26, 0, 0, 0, 0, time.UTC)
}

// GetRewindEvent builds the account's DysonFS highlights for one year: how
// many files landed and how many bytes they hold.
func (s *rewindService) GetRewindEvent(ctx context.Context, req *gen.DyRequestRewindEvent) (*gen.DyRewindEvent, error) {
	const serviceID = "drive"
	accountIDStr := strings.TrimSpace(req.GetAccountId())
	if accountIDStr == "" {
		return &gen.DyRewindEvent{ServiceId: serviceID}, nil
	}
	accountID, err := uuid.Parse(accountIDStr)
	if err != nil {
		return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: serviceID}, nil
	}
	if s.db == nil {
		return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: serviceID, Data: []byte("{}")}, nil
	}

	start, end := rewindWindow(int(req.GetYear()))
	stats, err := uploadStats(ctx, s.db, accountID, start, end)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(stats)
	if err != nil {
		return nil, err
	}
	return &gen.DyRewindEvent{AccountId: accountIDStr, ServiceId: serviceID, Data: raw}, nil
}

// uploadStats counts the year's non-derivative uploads and their bytes.
// Derivatives (thumbnails, compressions) hang off a source file, so they are
// excluded: they are not the user's own uploads.
func uploadStats(ctx context.Context, db *database.DB, accountID uuid.UUID, start, end time.Time) (map[string]any, error) {
	query := db.WithContext(ctx).Model(&database.CloudFile{}).
		Where("account_id = ? AND created_at >= ? AND created_at < ? AND is_folder = ? AND derived_from_id IS NULL",
			accountID, start, end, false)

	var count int64
	if err := query.Count(&count).Error; err != nil {
		return nil, err
	}
	stats := map[string]any{"file_count": count, "total_bytes": int64(0)}
	if count == 0 {
		return stats, nil
	}

	var totalBytes int64
	if err := db.WithContext(ctx).Model(&database.CloudFile{}).
		Joins("LEFT JOIN file_objects ON file_objects.id = cloud_files.object_id").
		Where("cloud_files.account_id = ? AND cloud_files.created_at >= ? AND cloud_files.created_at < ? AND cloud_files.is_folder = ? AND cloud_files.derived_from_id IS NULL",
			accountID, start, end, false).
		Select("coalesce(sum(file_objects.size), 0)").
		Scan(&totalBytes).Error; err != nil {
		return nil, err
	}
	stats["total_bytes"] = totalBytes
	return stats, nil
}
