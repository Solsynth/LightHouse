package posts

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/store"
)

func paymentTestHandler(t *testing.T) *handler {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := db.AutoMigrate(&store.PostEntity{}, &store.PostAwardEntity{}, &store.PostSponsorBidEntity{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return &handler{db: db, log: slog.Default()}
}

// The wallet re-publishes a paid order for a retried checkout and NATS is
// at-least-once, so the same award order event must settle exactly once —
// the duplicate redelivery is a successful no-op.
func TestAwardOrderEventSettlesOnce(t *testing.T) {
	h := paymentTestHandler(t)
	ctx := context.Background()

	postID, accountID, orderID := uuid.New(), uuid.New(), uuid.New()
	if err := h.db.Create(&store.PostEntity{ID: postID}).Error; err != nil {
		t.Fatal(err)
	}
	event := map[string]any{
		"order_id":           orderID.String(),
		"product_identifier": awardProductIdentifier,
		"meta": map[string]any{
			"account_id": accountID.String(),
			"post_id":    postID.String(),
			"amount":     "10",
			"attitude":   0,
			"message":    "great post",
		},
	}
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := h.handlePaymentEvent(ctx, payload); err != nil {
			t.Fatalf("delivery %d: %v", i+1, err)
		}
	}

	var awards []store.PostAwardEntity
	if err := h.db.Find(&awards).Error; err != nil {
		t.Fatal(err)
	}
	if len(awards) != 1 {
		t.Fatalf("awards = %d, want 1 (redelivery must not settle twice)", len(awards))
	}
	if awards[0].OrderID == nil || *awards[0].OrderID != orderID {
		t.Errorf("award order_id = %v, want %s", awards[0].OrderID, orderID)
	}
	var post store.PostEntity
	if err := h.db.First(&post, "id = ?", postID).Error; err != nil {
		t.Fatal(err)
	}
	if post.AwardedScore != 10 {
		t.Errorf("awarded_score = %v, want 10", post.AwardedScore)
	}

	// A different order for the same post settles as a new award.
	event["order_id"] = uuid.New().String()
	payload2, _ := json.Marshal(event)
	if err := h.handlePaymentEvent(ctx, payload2); err != nil {
		t.Fatalf("second order: %v", err)
	}
	var count int64
	h.db.Model(&store.PostAwardEntity{}).Count(&count)
	if count != 2 {
		t.Errorf("awards = %d, want 2 (distinct orders settle independently)", count)
	}
}

// Sponsor bids dedupe the same way.
func TestSponsorOrderEventConfirmsOnce(t *testing.T) {
	h := paymentTestHandler(t)
	ctx := context.Background()

	postID, accountID, orderID := uuid.New(), uuid.New(), uuid.New()
	event := map[string]any{
		"order_id":           orderID.String(),
		"product_identifier": sponsorProductIdentifier,
		"meta": map[string]any{
			"account_id": accountID.String(),
			"post_id":    postID.String(),
			"amount":     "500.5",
		},
	}
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := h.handlePaymentEvent(ctx, payload); err != nil {
			t.Fatalf("delivery %d: %v", i+1, err)
		}
	}

	var bids []store.PostSponsorBidEntity
	if err := h.db.Find(&bids).Error; err != nil {
		t.Fatal(err)
	}
	if len(bids) != 1 {
		t.Fatalf("bids = %d, want 1 (redelivery must not bid twice)", len(bids))
	}
	if bids[0].Amount != 500.5 {
		t.Errorf("bid amount = %v, want 500.5", bids[0].Amount)
	}
	if time.Until(bids[0].ExpiresAt) <= 0 {
		t.Errorf("bid already expired: %v", bids[0].ExpiresAt)
	}
}
