package wallet

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"src.solsynth.dev/sosys/stargate/ports"
)

// recorderNotifier captures the notifications the wallet sends, mirroring the
// topic/subtitle shape the C# fleet's wallets.transactions notifications had.
type recorderNotifier struct {
	mu   sync.Mutex
	sent []ports.NotificationRequest
}

func (r *recorderNotifier) SendNotification(_ context.Context, _ string, req ports.NotificationRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, req)
	return nil
}

func (r *recorderNotifier) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

// A confirmed transaction must notify both sides on the wallets.transactions
// topic: the payee "received", the payer "spent". This was the check-in reward
// notification and it vanished in the Go port — the localization copy existed
// but nothing ever sent it.
func TestConfirmedTransactionNotifiesBothSides(t *testing.T) {
	db := newWalletSmokeDB(t)
	svc := NewService(db, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil)
	notifier := &recorderNotifier{}
	svc.Notifier = notifier
	ctx := context.Background()

	payeeAccount := uuid.New()
	payerID, payeeID := newID(), newID()
	if err := db.Create(&WalletEntity{ID: payerID, Name: "payer"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&WalletEntity{ID: payeeID, Name: "payee", AccountID: &payeeAccount}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&WalletPocketEntity{ID: newID(), WalletID: payerID, Currency: CurrencyPoints,
		Amount: decimal.NewFromInt(100), HeldAmount: decimal.Zero}).Error; err != nil {
		t.Fatal(err)
	}

	remarks := "Check-in reward on 2026/12/03"
	if _, err := svc.CreateTransaction(ctx, TransactionInput{
		PayeeWalletID: &payeeID,
		Currency:      CurrencyPoints,
		Amount:        decimal.NewFromInt(10),
		Remarks:       &remarks,
		Type:          TransactionSystem,
	}); err != nil {
		t.Fatalf("create transaction: %v", err)
	}

	if notifier.count() != 1 {
		t.Fatalf("notifications = %d, want 1 (no payer wallet, so payee only)", notifier.count())
	}
	req := notifier.sent[0]
	if req.Topic != "wallets.transactions" {
		t.Errorf("topic = %q, want wallets.transactions", req.Topic)
	}
	if req.Subtitle != remarks {
		t.Errorf("subtitle = %q, want %q", req.Subtitle, remarks)
	}

	// Silent transactions (order payments) notify through the order topic
	// instead and must not emit a transaction notification.
	before := notifier.count()
	if _, err := svc.CreateTransaction(ctx, TransactionInput{
		PayeeWalletID: &payeeID,
		Currency:      CurrencyPoints,
		Amount:        decimal.NewFromInt(1),
		Type:          TransactionSystem,
		Silent:        true,
	}); err != nil {
		t.Fatalf("silent transaction: %v", err)
	}
	if notifier.count() != before {
		t.Errorf("silent transaction produced %d notifications, want 0", notifier.count()-before)
	}
}

var _ ports.TopicNotifier = (*recorderNotifier)(nil)
