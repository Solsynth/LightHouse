package wallet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"google.golang.org/grpc"
	"gorm.io/gorm"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/stargate/grpcclient"
	"src.solsynth.dev/sosys/stargate/middleware"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/permission"
)

// ── fakes and fixtures ─────────────────────────────────────────────────────

type invoiceStubResolver struct {
	publisherID uuid.UUID
	err         error
}

func (r invoiceStubResolver) PublisherIDForApp(context.Context, uuid.UUID) (uuid.UUID, error) {
	return r.publisherID, r.err
}

type invoiceStubPerm struct {
	allow bool
}

func (p invoiceStubPerm) HasPermission(context.Context, uuid.UUID, string) (bool, error) {
	return p.allow, nil
}

type invoiceStubAuthorizedApps struct {
	mu     sync.Mutex
	scopes []string
	err    error
}

func (s *invoiceStubAuthorizedApps) GetAuthorizedAppScopes(context.Context, string, string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return append([]string(nil), s.scopes...), nil
}

type invoiceFakeDevelop struct {
	gen.DyCustomAppServiceClient
	app    *gen.DyCustomApp
	slug   string
	secret string
}

func (f *invoiceFakeDevelop) GetCustomApp(_ context.Context, in *gen.DyGetCustomAppRequest, _ ...grpc.CallOption) (*gen.DyGetCustomAppResponse, error) {
	if f.app == nil || in.GetSlug() != f.slug {
		return nil, errors.New("not found")
	}
	return &gen.DyGetCustomAppResponse{App: f.app}, nil
}

func (f *invoiceFakeDevelop) CheckCustomAppSecret(_ context.Context, in *gen.DyCheckCustomAppSecretRequest, _ ...grpc.CallOption) (*gen.DyCheckCustomAppSecretResponse, error) {
	valid := f.app != nil && in.GetAppId() == f.app.GetId() && in.GetSecret() == f.secret
	return &gen.DyCheckCustomAppSecretResponse{Valid: valid}, nil
}

type invoiceFixture struct {
	ctx        context.Context
	db         *gorm.DB
	svc        *Service
	appID      uuid.UUID
	publisher  uuid.UUID
	accountID  uuid.UUID
	walletID   uuid.UUID
	payeeID    uuid.UUID
	merchantID uuid.UUID
}

func newInvoiceFixture(t *testing.T, balance int64) *invoiceFixture {
	t.Helper()
	db := newWalletSmokeDB(t)
	svc := NewService(db, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil)
	ctx := context.Background()

	appID, publisherID, accountID := newID(), newID(), newID()
	walletID := newID()
	if err := db.Create(&WalletEntity{ID: walletID, AccountID: &accountID, Name: "payer", IsPrimary: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&WalletPocketEntity{ID: newID(), WalletID: walletID, Currency: CurrencyGolds,
		Amount: decimal.NewFromInt(balance), HeldAmount: decimal.Zero}).Error; err != nil {
		t.Fatal(err)
	}
	payeeID := newID()
	if err := db.Create(&WalletEntity{ID: payeeID, Name: "merchant"}).Error; err != nil {
		t.Fatal(err)
	}
	merchantID := newID()
	if err := db.Create(&MerchantEntity{ID: merchantID, PublisherID: publisherID, PaymentWalletID: &payeeID}).Error; err != nil {
		t.Fatal(err)
	}
	svc.SetAppPublisherResolver(invoiceStubResolver{publisherID: publisherID})
	return &invoiceFixture{
		ctx:        ctx,
		db:         db,
		svc:        svc,
		appID:      appID,
		publisher:  publisherID,
		accountID:  accountID,
		walletID:   walletID,
		payeeID:    payeeID,
		merchantID: merchantID,
	}
}

func (f *invoiceFixture) input(reference string, autoCharge bool, items ...InvoiceItemInput) InvoiceInput {
	return InvoiceInput{
		AppID:          f.appID,
		PayerAccountID: f.accountID,
		Reference:      reference,
		Currency:       CurrencyGolds,
		AutoCharge:     autoCharge,
		Items:          items,
	}
}

func invoiceCount(t *testing.T, db *gorm.DB, where string, args ...any) int64 {
	t.Helper()
	var count int64
	query := db.Model(&WalletOrderEntity{}).Where(where, args...)
	if err := query.Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func transactionCount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&WalletTransactionEntity{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func settlementCount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&MerchantSettlementEntity{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func pocketAmount(t *testing.T, db *gorm.DB, walletID uuid.UUID) decimal.Decimal {
	t.Helper()
	var pocket WalletPocketEntity
	if err := db.First(&pocket, "wallet_id = ? AND currency = ?", walletID, CurrencyGolds).Error; err != nil {
		t.Fatal(err)
	}
	return pocket.Amount
}

// ── service tests ──────────────────────────────────────────────────────────

func TestCreateInvoiceIsIdempotent(t *testing.T) {
	f := newInvoiceFixture(t, 100)
	invoice, created, paymentError, err := f.svc.CreateInvoice(f.ctx, f.input("ref-idem", false,
		InvoiceItemInput{Description: "first", Amount: decimal.RequireFromString("1.25")},
		InvoiceItemInput{Description: "second", Amount: decimal.RequireFromString("2.50")},
	))
	if err != nil {
		t.Fatalf("CreateInvoice() error = %v", err)
	}
	if !created || paymentError != "" {
		t.Fatalf("created = %v, paymentError = %q, want true and empty", created, paymentError)
	}
	if invoice.Status != "open" || !invoice.Amount.Equal(decimal.RequireFromString("3.75")) {
		t.Fatalf("invoice = %+v, want open 3.75", invoice)
	}
	if len(invoice.Items) != 2 || invoice.Items[0].Description != "first" || !invoice.Items[0].Amount.Equal(decimal.RequireFromString("1.25")) ||
		invoice.Items[1].Description != "second" || !invoice.Items[1].Amount.Equal(decimal.RequireFromString("2.50")) {
		t.Fatalf("items = %+v, want first 1.25 and second 2.50", invoice.Items)
	}
	if invoice.AppID != f.appID.String() || invoice.AppIdentifier != invoiceAppIdentifierPrefix+f.appID.String() {
		t.Fatalf("app = %q / %q", invoice.AppID, invoice.AppIdentifier)
	}
	if invoice.PayerWalletID != f.walletID.String() || invoice.PayeeWalletID != f.payeeID.String() {
		t.Fatalf("wallets = %q / %q", invoice.PayerWalletID, invoice.PayeeWalletID)
	}
	if got := invoiceCount(t, f.db, "kind = ? AND reference = ?", OrderKindQueued, "ref-idem"); got != 1 {
		t.Fatalf("invoice orders = %d, want 1", got)
	}
	var order WalletOrderEntity
	if err := f.db.First(&order, "id = ?", invoice.ID).Error; err != nil {
		t.Fatal(err)
	}
	if order.Kind != OrderKindQueued || order.AutoCharge || order.Reference == nil || *order.Reference != "ref-idem" {
		t.Fatalf("order kind/auto/reference = %d/%v/%v", order.Kind, order.AutoCharge, order.Reference)
	}

	changed := f.input("ref-idem", false,
		InvoiceItemInput{Description: "different", Amount: decimal.RequireFromString("9.99")},
	)
	changed.Currency = CurrencyPoints
	replay, created, paymentError, err := f.svc.CreateInvoice(f.ctx, changed)
	if err != nil {
		t.Fatalf("replay CreateInvoice() error = %v", err)
	}
	if created || paymentError != "" || replay.ID != invoice.ID {
		t.Fatalf("replay = created %v, paymentError %q, id %q; want false, empty, %q", created, paymentError, replay.ID, invoice.ID)
	}
	if got := invoiceCount(t, f.db, "kind = ? AND reference = ?", OrderKindQueued, "ref-idem"); got != 1 {
		t.Fatalf("invoice orders after replay = %d, want 1", got)
	}
	var itemCount int64
	if err := f.db.Model(&WalletOrderItemEntity{}).Where("order_id = ?", order.ID).Count(&itemCount).Error; err != nil {
		t.Fatal(err)
	}
	if itemCount != 2 {
		t.Fatalf("invoice item rows = %d, want 2 (no second item set)", itemCount)
	}
}

func TestInvoiceWithoutMerchantPayoutWalletPaysSystem(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*invoiceFixture)
	}{
		{
			name: "null wallet id",
			setup: func(f *invoiceFixture) {
				if err := f.db.Model(&MerchantEntity{}).Where("id = ?", f.merchantID).
					Update("payment_wallet_id", nil).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing merchant",
			setup: func(f *invoiceFixture) {
				if err := f.db.Delete(&MerchantEntity{}, "id = ?", f.merchantID).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInvoiceFixture(t, 100)
			tc.setup(f)

			invoice, created, paymentError, err := f.svc.CreateInvoice(f.ctx, f.input("ref-system", true,
				InvoiceItemInput{Description: "usage", Amount: decimal.NewFromInt(10)}))
			if err != nil {
				t.Fatalf("CreateInvoice() error = %v", err)
			}
			if !created || paymentError != "" || invoice.Status != "paid" {
				t.Fatalf("created=%v paymentError=%q status=%q, want true/empty/paid", created, paymentError, invoice.Status)
			}
			if invoice.PayeeWalletID != "" {
				t.Fatalf("payee wallet = %q, want empty for system payment", invoice.PayeeWalletID)
			}
			if got := pocketAmount(t, f.db, f.walletID); !got.Equal(decimal.NewFromInt(90)) {
				t.Fatalf("payer pocket = %s, want 90", got)
			}
			if got := transactionCount(t, f.db); got != 1 {
				t.Fatalf("transactions = %d, want 1", got)
			}
			if got := settlementCount(t, f.db); got != 0 {
				t.Fatalf("settlements = %d, want 0", got)
			}
			var tx WalletTransactionEntity
			if err := f.db.First(&tx).Error; err != nil {
				t.Fatal(err)
			}
			if tx.PayeeWalletID != nil {
				t.Fatalf("transaction payee = %s, want nil", *tx.PayeeWalletID)
			}
		})
	}
}

func TestInvoiceAutoChargeRunsOnceUnderConcurrency(t *testing.T) {
	f := newInvoiceFixture(t, 100)
	item := InvoiceItemInput{Description: "usage", Amount: decimal.NewFromInt(30)}

	const workers = 8
	var wg sync.WaitGroup
	ids := make([]string, workers)
	statuses := make([]string, workers)
	errsCh := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			invoice, _, paymentError, err := f.svc.CreateInvoice(f.ctx, f.input("ref-concurrent", true, item))
			if err != nil {
				errsCh[index] = err
				return
			}
			if paymentError != "" {
				errsCh[index] = fmt.Errorf("paymentError = %q", paymentError)
				return
			}
			ids[index] = invoice.ID
			statuses[index] = invoice.Status
		}(i)
	}
	wg.Wait()
	for i, err := range errsCh {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	for i := range workers {
		if ids[i] != ids[0] {
			t.Fatalf("worker %d invoice id = %q, want %q", i, ids[i], ids[0])
		}
		if statuses[i] != "paid" {
			t.Fatalf("worker %d status = %q, want paid", i, statuses[i])
		}
	}
	invoiceID, err := uuid.Parse(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if got := invoiceCount(t, f.db, "kind = ? AND reference = ?", OrderKindQueued, "ref-concurrent"); got != 1 {
		t.Fatalf("invoice rows = %d, want 1", got)
	}
	if got := transactionCount(t, f.db); got != 1 {
		t.Fatalf("transactions = %d, want 1", got)
	}
	if got := settlementCount(t, f.db); got != 1 {
		t.Fatalf("settlements = %d, want 1", got)
	}
	if got := pocketAmount(t, f.db, f.walletID); !got.Equal(decimal.NewFromInt(70)) {
		t.Fatalf("payer pocket = %s, want 70", got)
	}
	var settlement MerchantSettlementEntity
	if err := f.db.First(&settlement).Error; err != nil {
		t.Fatal(err)
	}
	if settlement.OrderID == nil || *settlement.OrderID != invoiceID || !settlement.Amount.Equal(decimal.NewFromInt(30)) {
		t.Fatalf("settlement = %+v, want order %s amount 30", settlement, invoiceID)
	}

	replay, created, paymentError, err := f.svc.CreateInvoice(f.ctx, f.input("ref-concurrent", true, item))
	if err != nil {
		t.Fatalf("replay error = %v", err)
	}
	if created || paymentError != "" || replay.ID != invoiceID.String() || replay.Status != "paid" {
		t.Fatalf("replay = created %v, paymentError %q, id %q, status %q", created, paymentError, replay.ID, replay.Status)
	}
	if got := transactionCount(t, f.db); got != 1 {
		t.Fatalf("transactions after replay = %d, want 1", got)
	}
	if got := settlementCount(t, f.db); got != 1 {
		t.Fatalf("settlements after replay = %d, want 1", got)
	}
	if got := pocketAmount(t, f.db, f.walletID); !got.Equal(decimal.NewFromInt(70)) {
		t.Fatalf("payer pocket after replay = %s, want 70", got)
	}
}

func TestInvoiceInsufficientFundsRecoveryAndVoid(t *testing.T) {
	f := newInvoiceFixture(t, 5)
	invoice, created, paymentError, err := f.svc.CreateInvoice(f.ctx, f.input("ref-insufficient", true,
		InvoiceItemInput{Description: "usage", Amount: decimal.NewFromInt(10)}))
	if err != nil {
		t.Fatalf("CreateInvoice() error = %v", err)
	}
	if !created || paymentError != "insufficient_funds" || invoice.Status != "open" {
		t.Fatalf("created=%v paymentError=%q status=%q, want true/insufficient_funds/open", created, paymentError, invoice.Status)
	}
	if got := transactionCount(t, f.db); got != 0 {
		t.Fatalf("transactions = %d, want 0 after insufficient funds", got)
	}
	if got := settlementCount(t, f.db); got != 0 {
		t.Fatalf("settlements = %d, want 0 after insufficient funds", got)
	}

	if err := f.db.Model(&WalletPocketEntity{}).Where("wallet_id = ? AND currency = ?", f.walletID, CurrencyGolds).
		Update("amount", decimal.NewFromInt(15)).Error; err != nil {
		t.Fatal(err)
	}
	id, _ := uuid.Parse(invoice.ID)
	paid, paymentError, err := f.svc.PayInvoice(f.ctx, id, f.accountID)
	if err != nil {
		t.Fatalf("PayInvoice() error = %v", err)
	}
	if paymentError != "" || paid.Status != "paid" || paid.TransactionID == nil {
		t.Fatalf("paid = %+v, paymentError=%q", paid, paymentError)
	}
	if got := transactionCount(t, f.db); got != 1 {
		t.Fatalf("transactions = %d, want 1", got)
	}
	if got := settlementCount(t, f.db); got != 1 {
		t.Fatalf("settlements = %d, want 1", got)
	}

	// A mismatched payer cannot pay someone else's invoice.
	otherAccount := newID()
	unpaid, _, _, err := f.svc.CreateInvoice(f.ctx, f.input("ref-void", false,
		InvoiceItemInput{Description: "usage", Amount: decimal.NewFromInt(1)}))
	if err != nil {
		t.Fatalf("CreateInvoice() open error = %v", err)
	}
	unpaidID, _ := uuid.Parse(unpaid.ID)
	if _, _, err := f.svc.PayInvoice(f.ctx, unpaidID, otherAccount); !errors.Is(err, ErrInvoiceNotFound) {
		t.Fatalf("PayInvoice(other) error = %v, want ErrInvoiceNotFound", err)
	}
	voided, err := f.svc.VoidInvoice(f.ctx, unpaidID, f.appID)
	if err != nil {
		t.Fatalf("VoidInvoice() error = %v", err)
	}
	if voided.Status != "void" {
		t.Fatalf("voided status = %q, want void", voided.Status)
	}
	if _, _, err := f.svc.ChargeInvoice(f.ctx, unpaidID, f.appID); !errors.Is(err, ErrInvoiceNotOpen) {
		t.Fatalf("ChargeInvoice(void) error = %v, want ErrInvoiceNotOpen", err)
	}
	if _, err := f.svc.VoidInvoice(f.ctx, unpaidID, f.appID); !errors.Is(err, ErrInvoiceNotOpen) {
		t.Fatalf("VoidInvoice(void) error = %v, want ErrInvoiceNotOpen", err)
	}
}

func TestInvoiceNotificationsSkipPurchaseHooks(t *testing.T) {
	f := newInvoiceFixture(t, 100)
	notifier := &recorderNotifier{}
	f.svc.Notifier = notifier
	var hookCalls int
	f.svc.OrderHooks = append(f.svc.OrderHooks, func(context.Context, *WalletOrderEntity) error {
		hookCalls++
		return nil
	})

	invoice, _, _, err := f.svc.CreateInvoice(f.ctx, f.input("ref-notify", false,
		InvoiceItemInput{Description: "usage", Amount: decimal.RequireFromString("3.75")}))
	if err != nil {
		t.Fatalf("CreateInvoice() error = %v", err)
	}
	if len(notifier.sent) != 1 {
		t.Fatalf("notifications after issue = %d, want 1", len(notifier.sent))
	}
	issued := notifier.sent[0]
	if issued.Topic != "wallets.invoices" || issued.Title != "New Invoice" {
		t.Fatalf("issued notification = %+v, want wallets.invoices / New Invoice", issued)
	}
	if !strings.Contains(issued.Body, "3.75") || !strings.Contains(issued.Body, "Golds") {
		t.Fatalf("issued body = %q, want amount and currency", issued.Body)
	}

	id, _ := uuid.Parse(invoice.ID)
	paid, _, err := f.svc.PayInvoice(f.ctx, id, f.accountID)
	if err != nil {
		t.Fatalf("PayInvoice() error = %v", err)
	}
	if paid.Status != "paid" {
		t.Fatalf("paid status = %q", paid.Status)
	}
	if len(notifier.sent) != 2 {
		t.Fatalf("notifications after pay = %d, want 2", len(notifier.sent))
	}
	paidNote := notifier.sent[1]
	if paidNote.Topic != "wallets.invoices" || paidNote.Title != "Invoice Paid" {
		t.Fatalf("paid notification = %+v, want wallets.invoices / Invoice Paid", paidNote)
	}
	for _, note := range notifier.sent {
		if note.Topic == "wallets.orders.paid" {
			t.Fatalf("invoice emitted order-paid notification: %+v", note)
		}
	}
	if hookCalls != 0 {
		t.Fatalf("order hooks invoked %d times for invoice, want 0", hookCalls)
	}
}

// ── HTTP tests ─────────────────────────────────────────────────────────────

type invoiceTestServer struct {
	fixture *invoiceFixture
	deps    *Deps
	develop *invoiceFakeDevelop
	perm    *invoiceStubPerm
	apps    *invoiceStubAuthorizedApps
}

func newInvoiceTestServer(t *testing.T) *invoiceTestServer {
	t.Helper()
	f := newInvoiceFixture(t, 100)
	develop := &invoiceFakeDevelop{
		slug:   "persona",
		secret: "shh",
		app:    &gen.DyCustomApp{Id: f.appID.String(), Slug: "persona", Name: "Persona"},
	}
	perm := &invoiceStubPerm{allow: true}
	apps := &invoiceStubAuthorizedApps{scopes: []string{permission.WalletInvoices}}
	deps := &Deps{
		Service:        f.svc,
		Perm:           perm,
		AuthorizedApps: apps,
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		Clients:        &grpcclient.Clients{Develop: develop},
	}
	return &invoiceTestServer{fixture: f, deps: deps, develop: develop, perm: perm, apps: apps}
}

type invoiceTestIdentity struct {
	user    *model.Account
	session *model.AuthSession
}

func (s *invoiceTestServer) router(identity invoiceTestIdentity) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		if identity.user != nil {
			ctx = middleware.WithCurrentUser(ctx, identity.user)
		}
		if identity.session != nil {
			ctx = middleware.WithCurrentSession(ctx, identity.session)
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	api := r.Group("/api")
	registerInvoiceHTTP(api, s.deps)
	registerOrderHTTP(api, s.deps)
	return r
}

func (s *invoiceTestServer) oauthIdentity(scopes []string) invoiceTestIdentity {
	f := s.fixture
	app := f.appID.String()
	return invoiceTestIdentity{
		user: &model.Account{Id: f.accountID.String()},
		session: &model.AuthSession{
			Type:      model.SessionTypeOAuth,
			AppId:     &app,
			AccountId: f.accountID.String(),
			Scopes:    scopes,
		},
	}
}

func doInvoiceJSON(t *testing.T, r *gin.Engine, method, path, body string, basicUser, basicPass string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if basicUser != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid error body %q: %v", w.Body.String(), err)
	}
	if code, ok := body["code"].(string); ok {
		return code
	}
	if code, ok := body["error"].(string); ok {
		return code
	}
	t.Fatalf("error body has no code: %s", w.Body.String())
	return ""
}

func TestInvoiceHTTPAuthAndVisibility(t *testing.T) {
	server := newInvoiceTestServer(t)
	f := server.fixture
	body := `{"reference":"http-1","currency":"golds","items":[{"description":"usage","amount":2.5}]}`

	// OAuth session with scope + account permission creates 201.
	r := server.router(server.oauthIdentity([]string{permission.WalletInvoices}))
	w := doInvoiceJSON(t, r, http.MethodPost, "/api/invoices", body, "", "")
	if w.Code != http.StatusCreated {
		t.Fatalf("oauth create status = %d, body = %s", w.Code, w.Body.String())
	}
	var created Invoice
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created invoice: %v", err)
	}
	if created.ID == "" || created.Status != "open" || created.AppID != f.appID.String() {
		t.Fatalf("created = %+v", created)
	}

	// A login session without an app is refused.
	login := invoiceTestIdentity{user: &model.Account{Id: f.accountID.String()}}
	r = server.router(login)
	w = doInvoiceJSON(t, r, http.MethodPost, "/api/invoices", `{"reference":"http-2","currency":"golds","items":[{"description":"usage","amount":1}]}`, "", "")
	if w.Code != http.StatusForbidden || errorCode(t, w) != "WALLET_INVOICE_APP_REQUIRED" {
		t.Fatalf("login status = %d code = %q, want 403 WALLET_INVOICE_APP_REQUIRED", w.Code, errorCode(t, w))
	}

	// OAuth scope missing.
	server.perm.allow = true
	r = server.router(server.oauthIdentity(nil))
	w = doInvoiceJSON(t, r, http.MethodPost, "/api/invoices", `{"reference":"http-3","currency":"golds","items":[{"description":"usage","amount":1}]}`, "", "")
	if w.Code != http.StatusForbidden || errorCode(t, w) != "WALLET_INVOICE_SCOPE_REQUIRED" {
		t.Fatalf("missing scope status = %d code = %q, want 403 WALLET_INVOICE_SCOPE_REQUIRED", w.Code, errorCode(t, w))
	}

	// OAuth permission missing.
	server.perm.allow = false
	r = server.router(server.oauthIdentity([]string{permission.WalletInvoices}))
	w = doInvoiceJSON(t, r, http.MethodPost, "/api/invoices", `{"reference":"http-4","currency":"golds","items":[{"description":"usage","amount":1}]}`, "", "")
	if w.Code != http.StatusForbidden || errorCode(t, w) != "WALLET_INVOICE_SCOPE_REQUIRED" {
		t.Fatalf("missing permission status = %d code = %q, want 403 WALLET_INVOICE_SCOPE_REQUIRED", w.Code, errorCode(t, w))
	}

	// Basic credentials need the durable authorized-app scope.
	server.perm.allow = true
	server.apps.scopes = nil
	r = server.router(invoiceTestIdentity{})
	basicBody := fmt.Sprintf(`{"reference":"http-basic-1","account_id":"%s","currency":"golds","items":[{"description":"usage","amount":1}]}`, f.accountID)
	w = doInvoiceJSON(t, r, http.MethodPost, "/api/invoices", basicBody, "persona", "shh")
	if w.Code != http.StatusForbidden || errorCode(t, w) != "WALLET_INVOICE_SCOPE_REQUIRED" {
		t.Fatalf("basic unscoped status = %d code = %q, want 403 WALLET_INVOICE_SCOPE_REQUIRED", w.Code, errorCode(t, w))
	}
	server.apps.scopes = []string{permission.WalletInvoices}
	basicBody = fmt.Sprintf(`{"reference":"http-basic-2","account_id":"%s","currency":"golds","items":[{"description":"usage","amount":1}]}`, f.accountID)
	w = doInvoiceJSON(t, r, http.MethodPost, "/api/invoices", basicBody, "persona", "shh")
	if w.Code != http.StatusCreated {
		t.Fatalf("basic scoped status = %d, body = %s", w.Code, w.Body.String())
	}

	// Invoices stay hidden from the public purchase-order route but are visible
	// to their payer through the invoice route.
	userIdentity := invoiceTestIdentity{user: &model.Account{Id: f.accountID.String()}}
	r = server.router(userIdentity)
	w = doInvoiceJSON(t, r, http.MethodGet, "/api/orders/"+created.ID, "", "", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET /api/orders/{invoice} status = %d, body = %s", w.Code, w.Body.String())
	}
	w = doInvoiceJSON(t, r, http.MethodGet, "/api/invoices/mine/"+created.ID, "", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/invoices/mine/{id} status = %d, body = %s", w.Code, w.Body.String())
	}
	var own Invoice
	if err := json.Unmarshal(w.Body.Bytes(), &own); err != nil {
		t.Fatalf("decode own invoice: %v", err)
	}
	if own.ID != created.ID {
		t.Fatalf("own invoice id = %q, want %q", own.ID, created.ID)
	}
}

var _ middleware.PermissionChecker = invoiceStubPerm{}
var _ AuthorizedAppScopes = (*invoiceStubAuthorizedApps)(nil)
var _ AppPublisherResolver = invoiceStubResolver{}
