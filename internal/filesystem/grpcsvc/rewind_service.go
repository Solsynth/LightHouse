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

	// Category breakdown by MIME prefix (images, videos, audio, documents, archives, other).
	type mimeRow struct {
		MimeType string `gorm:"column:mime_type"`
		Count    int64  `gorm:"column:count"`
		Bytes    int64  `gorm:"column:bytes"`
	}
	var mimeRows []mimeRow
	if err := db.WithContext(ctx).Model(&database.CloudFile{}).
		Joins("LEFT JOIN file_objects ON file_objects.id = cloud_files.object_id").
		Where("cloud_files.account_id = ? AND cloud_files.created_at >= ? AND cloud_files.created_at < ? AND cloud_files.is_folder = ? AND cloud_files.derived_from_id IS NULL",
			accountID, start, end, false).
		Select("coalesce(file_objects.mime_type, '') AS mime_type, count(*) AS count, coalesce(sum(file_objects.size), 0) AS bytes").
		Group("coalesce(file_objects.mime_type, '')").
		Scan(&mimeRows).Error; err == nil && len(mimeRows) > 0 {
		type catAgg struct {
			Count int64
			Bytes int64
		}
		cats := map[string]*catAgg{}
		for _, r := range mimeRows {
			cat := classifyMime(r.MimeType)
			if cats[cat] == nil {
				cats[cat] = &catAgg{}
			}
			cats[cat].Count += r.Count
			cats[cat].Bytes += r.Bytes
		}
		breakdown := make([]map[string]any, 0, len(cats))
		for _, cat := range []string{"images", "videos", "audio", "documents", "archives", "other"} {
			if agg := cats[cat]; agg != nil && agg.Count > 0 {
				breakdown = append(breakdown, map[string]any{
					"category": cat,
					"count":    agg.Count,
					"bytes":    agg.Bytes,
				})
			}
		}
		if len(breakdown) > 0 {
			stats["type_breakdown"] = breakdown
		}
	}

	// Largest single file uploaded in the year.
	var largest struct {
		Name     string `gorm:"column:name"`
		Size     int64  `gorm:"column:size"`
		MimeType string `gorm:"column:mime_type"`
	}
	if err := db.WithContext(ctx).Model(&database.CloudFile{}).
		Joins("JOIN file_objects ON file_objects.id = cloud_files.object_id").
		Where("cloud_files.account_id = ? AND cloud_files.created_at >= ? AND cloud_files.created_at < ? AND cloud_files.is_folder = ? AND cloud_files.derived_from_id IS NULL",
			accountID, start, end, false).
		Select("cloud_files.name AS name, file_objects.size AS size, coalesce(file_objects.mime_type, '') AS mime_type").
		Order("file_objects.size DESC").
		Limit(1).
		Scan(&largest).Error; err == nil && largest.Size > 0 {
		stats["largest_file"] = map[string]any{
			"name":      largest.Name,
			"size":      largest.Size,
			"mime_type": largest.MimeType,
		}
	}

	return stats, nil
}

func classifyMime(mime string) string {
	m := strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.HasPrefix(m, "image/"):
		return "images"
	case strings.HasPrefix(m, "video/"):
		return "videos"
	case strings.HasPrefix(m, "audio/"):
		return "audio"
	case strings.HasPrefix(m, "text/") || strings.Contains(m, "pdf") || strings.Contains(m, "document") || strings.Contains(m, "sheet") || strings.Contains(m, "presentation") || strings.Contains(m, "json") || strings.Contains(m, "markdown"):
		return "documents"
	case strings.Contains(m, "zip") || strings.Contains(m, "tar") || strings.Contains(m, "gzip") || strings.Contains(m, "7z") || strings.Contains(m, "rar") || strings.Contains(m, "archive"):
		return "archives"
	default:
		return "other"
	}
}
