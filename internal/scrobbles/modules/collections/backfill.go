package collections

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

type backfillItemRow struct {
	AccountID uuid.UUID
	CatalogID uuid.UUID
	Rating    *int
	Note      *string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type accountCatalogKey struct {
	accountID uuid.UUID
	catalogID uuid.UUID
}

// BackfillCollectionItemReviews repairs historical collection tracking items
// that have a rating (1-10) and/or note but are missing a corresponding catalog
// review. It is idempotent and respects soft-deleted reviews. No timeline
// events are published; this is history repair rather than live activity.
func BackfillCollectionItemReviews(ctx context.Context, db *gorm.DB) (int64, error) {
	if db == nil {
		return 0, nil
	}
	migrator := db.WithContext(ctx).Migrator()
	if !migrator.HasTable(&model.Review{}) || !migrator.HasTable(&model.CollectionItem{}) || !migrator.HasTable(&model.Collection{}) {
		return 0, nil
	}

	var rows []backfillItemRow
	err := db.WithContext(ctx).
		Table("collection_items").
		Select("collections.account_id, collection_items.catalog_id, collection_items.rating, collection_items.note, collection_items.created_at, collection_items.updated_at").
		Joins("JOIN collections ON collections.id = collection_items.collection_id").
		Where("collections.deleted_at IS NULL AND collection_items.catalog_id IS NOT NULL").
		Where("(collection_items.rating BETWEEN 1 AND 10 OR (collection_items.note IS NOT NULL AND TRIM(collection_items.note) <> ''))").
		Order("collection_items.updated_at DESC, collection_items.created_at DESC").
		Scan(&rows).Error
	if err != nil {
		return 0, err
	}

	seen := make(map[accountCatalogKey]struct{}, len(rows))
	var repaired int64
	for _, row := range rows {
		if row.AccountID == uuid.Nil || row.CatalogID == uuid.Nil {
			continue
		}
		key := accountCatalogKey{accountID: row.AccountID, catalogID: row.CatalogID}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}

		var validRating *int
		if row.Rating != nil && *row.Rating >= 1 && *row.Rating <= 10 {
			r := *row.Rating
			validRating = &r
		}
		var validBody *string
		if row.Note != nil && strings.TrimSpace(*row.Note) != "" {
			b := *row.Note
			validBody = &b
		}
		if validRating == nil && validBody == nil {
			continue
		}

		var existing model.Review
		err := db.WithContext(ctx).Unscoped().
			Where("account_id = ? AND catalog_id = ?", row.AccountID, row.CatalogID).
			Take(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			review := &model.Review{
				ID:        uuid.New(),
				AccountID: row.AccountID,
				CatalogID: row.CatalogID,
				Rating:    validRating,
				Body:      validBody,
				CreatedAt: row.CreatedAt,
				UpdatedAt: row.UpdatedAt,
			}
			if err := db.WithContext(ctx).Create(review).Error; err != nil {
				return repaired, err
			}
			repaired++
			continue
		}
		if err != nil {
			return repaired, err
		}
		if existing.DeletedAt.Valid {
			continue
		}

		changed := false
		if existing.Rating == nil && validRating != nil {
			existing.Rating = validRating
			changed = true
		}
		if (existing.Body == nil || strings.TrimSpace(*existing.Body) == "") && validBody != nil {
			existing.Body = validBody
			changed = true
		}
		if changed {
			if err := db.WithContext(ctx).Save(&existing).Error; err != nil {
				return repaired, err
			}
			repaired++
		}
	}

	return repaired, nil
}
