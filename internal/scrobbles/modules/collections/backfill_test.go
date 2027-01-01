package collections

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/scrobbles/model"
)

func TestBackfillCollectionItemReviews(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(&model.CatalogItem{}, &model.Collection{}, &model.CollectionItem{}, &model.Review{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	account := uuid.New()
	coll := &model.Collection{ID: uuid.New(), AccountID: account, Domain: model.DomainAnime, Kind: model.KindWatchlist, Name: "Watchlist"}
	if err := db.Create(coll).Error; err != nil {
		t.Fatalf("create collection: %v", err)
	}

	catMissing := uuid.New()
	catPartial := uuid.New()
	catDeleted := uuid.New()
	catEmpty := uuid.New()

	r9 := 9
	r8 := 8
	r7 := 7
	n1 := "Great show"
	n2 := "Added note"
	n3 := "Should stay deleted"
	past := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

	items := []model.CollectionItem{
		{ID: uuid.New(), CollectionID: coll.ID, CatalogID: &catMissing, Rating: &r9, Note: &n1, CreatedAt: past, UpdatedAt: past},
		{ID: uuid.New(), CollectionID: coll.ID, CatalogID: &catPartial, Rating: &r8, Note: &n2, CreatedAt: past, UpdatedAt: past},
		{ID: uuid.New(), CollectionID: coll.ID, CatalogID: &catDeleted, Rating: &r7, Note: &n3, CreatedAt: past, UpdatedAt: past},
		{ID: uuid.New(), CollectionID: coll.ID, CatalogID: &catEmpty, CreatedAt: past, UpdatedAt: past},
	}
	for i := range items {
		if err := db.Create(&items[i]).Error; err != nil {
			t.Fatalf("create item %d: %v", i, err)
		}
	}

	// Partial existing review: has rating=10, missing body. Backfill should fill body without overwriting rating=10.
	r10 := 10
	if err := db.Create(&model.Review{ID: uuid.New(), AccountID: account, CatalogID: catPartial, Rating: &r10}).Error; err != nil {
		t.Fatalf("create partial review: %v", err)
	}

	// Soft-deleted review: backfill must not resurrect it.
	deletedRev := &model.Review{ID: uuid.New(), AccountID: account, CatalogID: catDeleted, Rating: &r7}
	if err := db.Create(deletedRev).Error; err != nil {
		t.Fatalf("create deleted review: %v", err)
	}
	if err := db.Delete(deletedRev).Error; err != nil {
		t.Fatalf("soft delete review: %v", err)
	}

	repaired, err := BackfillCollectionItemReviews(context.Background(), db)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if repaired != 2 {
		t.Fatalf("repaired = %d, want 2", repaired)
	}

	var gotMissing model.Review
	if err := db.Where("account_id = ? AND catalog_id = ?", account, catMissing).First(&gotMissing).Error; err != nil {
		t.Fatalf("expected backfilled review for catMissing: %v", err)
	}
	if gotMissing.Rating == nil || *gotMissing.Rating != 9 || gotMissing.Body == nil || *gotMissing.Body != "Great show" {
		t.Fatalf("unexpected backfilled review: %+v", gotMissing)
	}

	var gotPartial model.Review
	if err := db.Where("account_id = ? AND catalog_id = ?", account, catPartial).First(&gotPartial).Error; err != nil {
		t.Fatalf("expected repaired review for catPartial: %v", err)
	}
	if gotPartial.Rating == nil || *gotPartial.Rating != 10 || gotPartial.Body == nil || *gotPartial.Body != "Added note" {
		t.Fatalf("unexpected partial review after backfill: %+v", gotPartial)
	}

	var deletedCount int64
	db.Model(&model.Review{}).Where("account_id = ? AND catalog_id = ?", account, catDeleted).Count(&deletedCount)
	if deletedCount != 0 {
		t.Fatalf("expected deleted review to stay deleted, got count %d", deletedCount)
	}

	var emptyCount int64
	db.Model(&model.Review{}).Where("account_id = ? AND catalog_id = ?", account, catEmpty).Count(&emptyCount)
	if emptyCount != 0 {
		t.Fatalf("expected no review for empty tracking item, got count %d", emptyCount)
	}

	// Second run must be a no-op.
	repaired2, err := BackfillCollectionItemReviews(context.Background(), db)
	if err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	if repaired2 != 0 {
		t.Fatalf("second backfill repaired = %d, want 0", repaired2)
	}
}
