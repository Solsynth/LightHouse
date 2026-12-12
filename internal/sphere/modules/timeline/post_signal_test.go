package timeline

import (
	"context"
	"log/slog"
	"math"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/postsignals"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

func TestPostSignalPenaltiesReadsReadyRowsOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(&store.PostSignalEntity{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	ready := uuid.New()
	pending := uuid.New()
	for _, row := range []store.PostSignalEntity{
		{
			ID: uuid.New(), PostID: ready, Status: store.PostSignalReady,
			Spam: 1, Toxicity: 0, Clickbait: 0, Quality: 1,
		},
		{
			ID: uuid.New(), PostID: pending, Status: store.PostSignalPending,
			Spam: 1, Toxicity: 1, Clickbait: 1, Quality: 0,
		},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("create signal: %v", err)
		}
	}

	svc := &service{db: db, log: slog.Default()}
	penalties := svc.postSignalPenalties(context.Background(), []model.Post{
		{ID: ready.String()},
		{ID: pending.String()},
	})
	if math.Abs(penalties[ready.String()]-postsignals.SpamWeight) > 1e-9 {
		t.Fatalf("ready penalty = %v, want %v", penalties[ready.String()], postsignals.SpamWeight)
	}
	if _, ok := penalties[pending.String()]; ok {
		t.Fatalf("pending row produced a penalty: %v", penalties[pending.String()])
	}
}
