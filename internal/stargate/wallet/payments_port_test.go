package wallet

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"src.solsynth.dev/sosys/stargate/ports"
)

// Progression rewards (check-in points, streak gold) used to be skipped
// silently when the account had no wallet. The C# fleet provisioned a wallet
// at sign-up, so its skip branch never fired; this port has no sign-up hook
// and Credit now provisions lazily instead.
func TestCreditProvisionsMissingWallet(t *testing.T) {
	db := newWalletSmokeDB(t)
	svc := NewService(db, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil)
	p := &PaymentsProvider{Service: svc}
	ctx := context.Background()

	accountID := uuid.New().String()
	if err := p.Credit(ctx, accountID, "points", "Check-in reward on 2026/12/01", 10); err != nil {
		t.Fatalf("first credit: %v", err)
	}

	parsed, _ := uuid.Parse(accountID)
	wallet, pockets, err := svc.GetAccountWallet(ctx, parsed)
	if err != nil {
		t.Fatalf("wallet after first credit: %v", err)
	}
	if wallet.AccountID == nil || *wallet.AccountID != parsed {
		t.Fatalf("wallet account = %v, want %s", wallet.AccountID, accountID)
	}
	if len(pockets) != 1 || !pockets[0].Amount.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("pockets = %+v, want one holding 10 points", pockets)
	}

	// A later reward must reuse the provisioned wallet, not spawn another.
	if err := p.Credit(ctx, accountID, "points", "Check-in reward on 2026/12/02", 5); err != nil {
		t.Fatalf("second credit: %v", err)
	}
	wallets, err := svc.GetAccountWallets(ctx, parsed)
	if err != nil {
		t.Fatalf("list wallets: %v", err)
	}
	if len(wallets) != 1 {
		t.Fatalf("wallets = %d, want 1 (the provisioned one)", len(wallets))
	}
	_, pockets, err = svc.GetAccountWallet(ctx, parsed)
	if err != nil {
		t.Fatalf("wallet after second credit: %v", err)
	}
	if len(pockets) != 1 || !pockets[0].Amount.Equal(decimal.NewFromInt(15)) {
		t.Fatalf("pockets = %+v, want one holding 15 points", pockets)
	}
}

var _ ports.Creditor = (*PaymentsProvider)(nil)
