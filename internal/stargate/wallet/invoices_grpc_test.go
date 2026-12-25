package wallet

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/stargate/permission"
)

func TestInvoiceGRPCCreateAndCharge(t *testing.T) {
	f := newInvoiceFixture(t, 100)
	deps := &Deps{
		Service:        f.svc,
		Perm:           invoiceStubPerm{allow: true},
		AuthorizedApps: &invoiceStubAuthorizedApps{scopes: []string{permission.WalletInvoices}},
	}
	handler := &dyInvoiceGRPC{d: deps}
	ctx := context.Background()

	created, err := handler.CreateInvoice(ctx, &gen.DyCreateInvoiceRequest{
		AppId:      f.appID.String(),
		AccountId:  f.accountID.String(),
		Reference:  "grpc-ref-1",
		Currency:   CurrencyGolds,
		AutoCharge: false,
		Metadata:   []byte(`{"persona_invoice_id":"local-1"}`),
		Items: []*gen.DyInvoiceItem{
			{Description: "generation (openai/gpt-4o)", Amount: "1.25"},
			{Description: "web_search/tavily", Amount: "2.50"},
		},
	})
	if err != nil {
		t.Fatalf("CreateInvoice() error = %v", err)
	}
	if !created.GetCreated() || created.GetInvoice().GetStatus() != "open" {
		t.Fatalf("created = %+v", created)
	}
	if created.GetInvoice().GetAmount() != "3.75" || len(created.GetInvoice().GetItems()) != 2 {
		t.Fatalf("invoice = %+v", created.GetInvoice())
	}
	if created.GetInvoice().GetAppId() != f.appID.String() || created.GetInvoice().GetAppIdentifier() != invoiceAppIdentifierPrefix+f.appID.String() {
		t.Fatalf("app = %q / %q", created.GetInvoice().GetAppId(), created.GetInvoice().GetAppIdentifier())
	}

	charged, err := handler.ChargeInvoice(ctx, &gen.DyChargeInvoiceRequest{
		AppId:     f.appID.String(),
		InvoiceId: created.GetInvoice().GetId(),
	})
	if err != nil {
		t.Fatalf("ChargeInvoice() error = %v", err)
	}
	if charged.GetInvoice().GetStatus() != "paid" || charged.GetInvoice().GetTransactionId() == "" {
		t.Fatalf("charged = %+v", charged)
	}
	if charged.GetPaymentError() != "" {
		t.Fatalf("payment_error = %q, want empty", charged.GetPaymentError())
	}

	// Replaying the same reference returns the paid invoice unchanged.
	replay, err := handler.CreateInvoice(ctx, &gen.DyCreateInvoiceRequest{
		AppId:      f.appID.String(),
		AccountId:  f.accountID.String(),
		Reference:  "grpc-ref-1",
		Currency:   CurrencyGolds,
		AutoCharge: true,
		Items:      []*gen.DyInvoiceItem{{Description: "changed", Amount: "9.99"}},
	})
	if err != nil {
		t.Fatalf("replay CreateInvoice() error = %v", err)
	}
	if replay.GetCreated() || replay.GetInvoice().GetId() != created.GetInvoice().GetId() || replay.GetInvoice().GetStatus() != "paid" {
		t.Fatalf("replay = %+v", replay)
	}
}

func TestInvoiceGRPCSyncUpdatesOpenAndFreezesPaid(t *testing.T) {
	f := newInvoiceFixture(t, 100)
	deps := &Deps{
		Service:        f.svc,
		Perm:           invoiceStubPerm{allow: true},
		AuthorizedApps: &invoiceStubAuthorizedApps{scopes: []string{permission.WalletInvoices}},
	}
	handler := &dyInvoiceGRPC{d: deps}
	ctx := context.Background()
	dueAt := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Second)

	created, err := handler.SyncInvoice(ctx, &gen.DySyncInvoiceRequest{
		AppId:     f.appID.String(),
		AccountId: f.accountID.String(),
		Reference: "grpc-sync-1",
		Currency:  CurrencyGolds,
		DueAt:     timestamppb.New(dueAt),
		Items:     []*gen.DyInvoiceItem{{Description: "Model Usage · openai/gpt-4o · pulsar · lyrics", Amount: "1.25"}},
	})
	if err != nil {
		t.Fatalf("SyncInvoice(create) error = %v", err)
	}
	if !created.GetCreated() || created.GetInvoice().GetStatus() != "open" || created.GetInvoice().GetAmount() != "1.25" {
		t.Fatalf("created = %+v", created)
	}
	invoiceID := created.GetInvoice().GetId()
	if created.GetInvoice().GetDueAt() == nil || !created.GetInvoice().GetDueAt().AsTime().Equal(dueAt) {
		t.Fatalf("due_at = %v, want %s", created.GetInvoice().GetDueAt(), dueAt)
	}

	synced, err := handler.SyncInvoice(ctx, &gen.DySyncInvoiceRequest{
		AppId:     f.appID.String(),
		AccountId: f.accountID.String(),
		Reference: "grpc-sync-1",
		Currency:  CurrencyGolds,
		DueAt:     timestamppb.New(dueAt),
		Items: []*gen.DyInvoiceItem{
			{Description: "Model Usage · openai/gpt-4o · pulsar · lyrics", Amount: "2.50"},
			{Description: "Search API · tavily · sphere", Amount: "0.50"},
		},
	})
	if err != nil {
		t.Fatalf("SyncInvoice(update) error = %v", err)
	}
	if synced.GetCreated() || synced.GetInvoice().GetId() != invoiceID || synced.GetInvoice().GetStatus() != "open" {
		t.Fatalf("synced = %+v", synced)
	}
	if synced.GetInvoice().GetAmount() != "3" || len(synced.GetInvoice().GetItems()) != 2 {
		t.Fatalf("updated invoice = %+v", synced.GetInvoice())
	}

	charged, err := handler.ChargeInvoice(ctx, &gen.DyChargeInvoiceRequest{
		AppId:     f.appID.String(),
		InvoiceId: invoiceID,
	})
	if err != nil {
		t.Fatalf("ChargeInvoice() error = %v", err)
	}
	if charged.GetInvoice().GetStatus() != "paid" {
		t.Fatalf("charged = %+v", charged)
	}

	frozen, err := handler.SyncInvoice(ctx, &gen.DySyncInvoiceRequest{
		AppId:     f.appID.String(),
		AccountId: f.accountID.String(),
		Reference: "grpc-sync-1",
		Currency:  CurrencyGolds,
		Items:     []*gen.DyInvoiceItem{{Description: "changed", Amount: "9.99"}},
	})
	if err != nil {
		t.Fatalf("SyncInvoice(paid) error = %v", err)
	}
	if frozen.GetInvoice().GetStatus() != "paid" || frozen.GetInvoice().GetAmount() != "3" {
		t.Fatalf("paid invoice changed: %+v", frozen.GetInvoice())
	}
}

func TestInvoiceGRPCRequiresAuthorizedScope(t *testing.T) {
	f := newInvoiceFixture(t, 100)
	deps := &Deps{
		Service:        f.svc,
		Perm:           invoiceStubPerm{allow: true},
		AuthorizedApps: &invoiceStubAuthorizedApps{scopes: nil},
	}
	handler := &dyInvoiceGRPC{d: deps}
	_, err := handler.CreateInvoice(context.Background(), &gen.DyCreateInvoiceRequest{
		AppId:     f.appID.String(),
		AccountId: f.accountID.String(),
		Reference: "grpc-ref-denied",
		Currency:  CurrencyGolds,
		Items:     []*gen.DyInvoiceItem{{Description: "usage", Amount: "1.00"}},
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("CreateInvoice() error = %v, want PermissionDenied", err)
	}
}
