package posts

import (
	"context"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/core"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/postsignals"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
	platformapp "src.solsynth.dev/sosys/lighthouse/shared/platform/app"
)

func TestFeaturedPostIDsUsesQualitySignals(t *testing.T) {
	db := testNotificationDB(t)
	if err := db.AutoMigrate(
		&store.PostReactionEntity{},
		&store.PostFeaturedRecordEntity{},
		&store.PostSignalEntity{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	publisherID := uuid.New()
	if err := db.Create(&store.PublisherEntity{
		ID:   publisherID,
		Type: int(model.PublisherIndividual),
		Name: "featured-test",
	}).Error; err != nil {
		t.Fatalf("create publisher: %v", err)
	}

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	createdAt := today.Add(-12 * time.Hour)
	content := "featured candidate"
	post := func(id uuid.UUID) {
		if err := db.Create(&store.PostEntity{
			ID:          id,
			PublisherID: publisherID,
			Content:     &content,
			Visibility:  int(model.VisibilityPublic),
			CreatedAt:   createdAt,
			PublishedAt: &createdAt,
		}).Error; err != nil {
			t.Fatalf("create post: %v", err)
		}
	}
	react := func(postID uuid.UUID, count int) {
		for i := 0; i < count; i++ {
			accountID := uuid.New()
			if err := db.Create(&store.PostReactionEntity{
				ID:        uuid.New(),
				Symbol:    "like",
				Attitude:  attitudePositive,
				PostID:    postID,
				AccountID: &accountID,
				IsLocal:   true,
			}).Error; err != nil {
				t.Fatalf("create reaction: %v", err)
			}
		}
	}
	signal := func(postID uuid.UUID, spam, toxicity, clickbait, quality float64) {
		if err := db.Create(&store.PostSignalEntity{
			ID:        uuid.New(),
			PostID:    postID,
			Status:    store.PostSignalReady,
			Spam:      spam,
			Toxicity:  toxicity,
			Clickbait: clickbait,
			Quality:   quality,
		}).Error; err != nil {
			t.Fatalf("create signal: %v", err)
		}
	}

	spamPost := uuid.New()
	clickbaitPost := uuid.New()
	greatPost := uuid.New()
	mehPost := uuid.New()
	plainPost := uuid.New()
	for _, id := range []uuid.UUID{spamPost, clickbaitPost, greatPost, mehPost, plainPost} {
		post(id)
	}
	react(spamPost, 100)
	react(clickbaitPost, 40)
	react(greatPost, 20)
	react(mehPost, 22)
	react(plainPost, 21)
	signal(spamPost, 0.99, 0, 0, 0.5)
	signal(clickbaitPost, 0, 0, 0.95, 0.5)
	signal(greatPost, 0, 0, 0, 0.95)
	signal(mehPost, 0, 0, 0.1, 0.2)

	h := &handler{
		db:   db,
		core: &core.Services{Env: &platformapp.Env{DB: db}},
		log:  slog.Default(),
	}
	ids, err := h.featuredPostIDs(context.Background())
	if err != nil {
		t.Fatalf("featuredPostIDs: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("featured ids = %v, want the three eligible posts", ids)
	}
	if ids[0] != greatPost {
		t.Errorf("first featured = %s, want the high-quality post %s", ids[0], greatPost)
	}
	if ids[1] != mehPost || ids[2] != plainPost {
		t.Errorf("featured order = %v, want [great meh plain]", ids)
	}

	var records []store.PostFeaturedRecordEntity
	if err := db.Where("post_id = ?", greatPost).Find(&records).Error; err != nil {
		t.Fatalf("load featured record: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("featured records = %d, want 1", len(records))
	}
	want := int(math.Round(postsignals.FeaturedScore(20, 0, 0, 0, 0.95)))
	if got := records[0].SocialCredits; got != want {
		t.Errorf("social credits = %v, want %v", got, want)
	}
}
