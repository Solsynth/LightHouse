package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/ports"
)

const invoiceAppIdentifierPrefix = "developer.app:"

// Invoice domain errors. The HTTP layer maps them to the public error codes.
var (
	ErrInvalidInvoice  = errors.New("invalid invoice")
	ErrInvoiceNotFound = errors.New("invoice not found")
	ErrInvoiceNotOpen  = errors.New("invoice is not open")
)

// InvoiceItemInput is one billed line on an invoice.
type InvoiceItemInput struct {
	Description string
	Amount      decimal.Decimal
}

// InvoiceInput describes an invoice an authorized app issues to a payer.
type InvoiceInput struct {
	AppID          uuid.UUID
	PayerAccountID uuid.UUID
	Reference      string
	Currency       string
	Description    *string
	DueAt          *time.Time
	AutoCharge     bool
	Metadata       map[string]any
	Items          []InvoiceItemInput
}

// Invoice is the public wire shape of an invoice.
type Invoice struct {
	ID            string          `json:"id"`
	Reference     string          `json:"reference"`
	Status        string          `json:"status"`
	Currency      string          `json:"currency"`
	Amount        decimal.Decimal `json:"amount"`
	Description   *string         `json:"description"`
	Items         []InvoiceItem   `json:"items"`
	AppID         string          `json:"app_id"`
	AppIdentifier string          `json:"app_identifier"`
	PayerWalletID string          `json:"payer_wallet_id"`
	PayeeWalletID string          `json:"payee_wallet_id"`
	TransactionID *string         `json:"transaction_id"`
	AutoCharge    bool            `json:"auto_charge"`
	DueAt         *model.Time     `json:"due_at"`
	CreatedAt     *model.Time     `json:"created_at"`
	UpdatedAt     *model.Time     `json:"updated_at"`
}

// InvoiceItem is one invoice line in the wire shape.
type InvoiceItem struct {
	Description string          `json:"description"`
	Amount      decimal.Decimal `json:"amount"`
}

// InvoiceFilter selects invoices for ListInvoices.
type InvoiceFilter struct {
	AccountID *uuid.UUID
	AppID     *uuid.UUID
	Currency  *string
	Status    *string
	Offset    int
	Take      int
}

// CreateInvoice issues an invoice or returns the existing one for the same
// (app, payer, reference). The bool reports whether a new invoice was created.
func (s *Service) CreateInvoice(ctx context.Context, in InvoiceInput) (*Invoice, bool, string, error) {
	if in.AppID == uuid.Nil || in.PayerAccountID == uuid.Nil {
		return nil, false, "", fmt.Errorf("%w: app_id and account_id are required", ErrInvalidInvoice)
	}
	reference, currency, err := normalizeInvoiceReferenceCurrency(in.Reference, in.Currency)
	if err != nil {
		return nil, false, "", err
	}
	items, total, err := normalizeInvoiceItems(in.Items)
	if err != nil {
		return nil, false, "", err
	}
	description, err := normalizeInvoiceDescription(in.Description)
	if err != nil {
		return nil, false, "", err
	}
	orderMeta, err := normalizeInvoiceMetadata(in.Metadata)
	if err != nil {
		return nil, false, "", err
	}

	payerWallet, _, err := s.GetAccountWallet(ctx, in.PayerAccountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrNotFound) {
			return nil, false, "", ErrNotFound
		}
		return nil, false, "", err
	}

	// A publisher without a payout wallet is paid to the system: the order
	// has no payee wallet, so the payer is debited without a merchant credit.
	payeeWalletID := s.resolveInvoicePayeeWallet(ctx, in.AppID)

	appIdentifier := invoiceAppIdentifierPrefix + in.AppID.String()
	existing, err := s.findInvoiceByReference(ctx, appIdentifier, payerWallet.ID, reference)
	if err != nil {
		return nil, false, "", err
	}
	if existing != nil {
		view, err := s.invoiceView(ctx, existing)
		if err != nil {
			return nil, false, "", err
		}
		if in.AutoCharge && existing.Status == OrderUnpaid {
			view, paymentError, err := s.attemptInvoicePayment(ctx, existing.ID, payerWallet)
			if err != nil {
				return nil, false, "", err
			}
			return view, false, paymentError, nil
		}
		return view, false, "", nil
	}

	var dueAt *time.Time
	if in.DueAt != nil {
		utc := in.DueAt.UTC()
		dueAt = &utc
	}
	orderItems := make([]OrderItemInput, 0, len(items))
	for _, item := range items {
		desc := item.Description
		orderItems = append(orderItems, OrderItemInput{
			ProductIdentifier: "",
			Quantity:          1,
			UnitPrice:         item.Amount,
			Currency:          currency,
			Description:       &desc,
		})
	}
	orderInput := OrderInput{
		PayerWalletID: &payerWallet.ID,
		PayeeWalletID: payeeWalletID,
		Currency:      currency,
		Amount:        total,
		AppIdentifier: &appIdentifier,
		Remarks:       description,
		Meta:          orderMeta,
		Items:         orderItems,
		Kind:          OrderKindQueued,
		Reference:     &reference,
		AutoCharge:    in.AutoCharge,
		DueAt:         dueAt,
	}

	var order *WalletOrderEntity
	err = s.DB.WithContext(ctx).Transaction(func(db *gorm.DB) error {
		var insertErr error
		order, insertErr = s.insertOrder(ctx, db, orderInput)
		return insertErr
	})
	if err != nil {
		// A concurrent request with the same reference won the insert.
		if concurrent, findErr := s.findInvoiceByReference(ctx, appIdentifier, payerWallet.ID, reference); findErr == nil && concurrent != nil {
			view, viewErr := s.invoiceView(ctx, concurrent)
			if viewErr != nil {
				return nil, false, "", viewErr
			}
			if in.AutoCharge && concurrent.Status == OrderUnpaid {
				view, paymentError, chargeErr := s.attemptInvoicePayment(ctx, concurrent.ID, payerWallet)
				if chargeErr != nil {
					return nil, false, "", chargeErr
				}
				return view, false, paymentError, nil
			}
			return view, false, "", nil
		}
		return nil, false, "", err
	}
	view, err := s.invoiceView(ctx, order)
	if err != nil {
		return nil, false, "", err
	}
	s.notifyInvoiceIssued(ctx, order, in.PayerAccountID)
	if in.AutoCharge {
		paidView, paymentError, err := s.attemptInvoicePayment(ctx, order.ID, payerWallet)
		if err != nil {
			return nil, false, "", err
		}
		return paidView, true, paymentError, nil
	}
	return view, true, "", nil
}

// SyncInvoice creates an invoice or updates the open one with the same (app,
// payer, reference) so an issuer can keep a running invoice current as usage
// accrues. It never charges; a paid or void invoice is returned unchanged for
// the issuer to reconcile.
func (s *Service) SyncInvoice(ctx context.Context, in InvoiceInput) (*Invoice, bool, error) {
	if in.AppID == uuid.Nil || in.PayerAccountID == uuid.Nil {
		return nil, false, fmt.Errorf("%w: app_id and account_id are required", ErrInvalidInvoice)
	}
	reference, currency, err := normalizeInvoiceReferenceCurrency(in.Reference, in.Currency)
	if err != nil {
		return nil, false, err
	}
	items, total, err := normalizeInvoiceItems(in.Items)
	if err != nil {
		return nil, false, err
	}
	description, err := normalizeInvoiceDescription(in.Description)
	if err != nil {
		return nil, false, err
	}
	orderMeta, err := normalizeInvoiceMetadata(in.Metadata)
	if err != nil {
		return nil, false, err
	}
	var dueAt *time.Time
	if in.DueAt != nil {
		utc := in.DueAt.UTC()
		dueAt = &utc
	}

	payerWallet, _, err := s.GetAccountWallet(ctx, in.PayerAccountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrNotFound) {
			return nil, false, ErrNotFound
		}
		return nil, false, err
	}
	appIdentifier := invoiceAppIdentifierPrefix + in.AppID.String()
	existing, err := s.findInvoiceByReference(ctx, appIdentifier, payerWallet.ID, reference)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		if existing.Currency != currency {
			return nil, false, fmt.Errorf("%w: currency cannot change for an existing invoice", ErrInvalidInvoice)
		}
		var updated WalletOrderEntity
		err = s.DB.WithContext(ctx).Transaction(func(db *gorm.DB) error {
			if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&updated, "id = ?", existing.ID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrInvoiceNotFound
				}
				return err
			}
			if updated.Status != OrderUnpaid {
				return nil
			}
			now := time.Now().UTC()
			updates := map[string]any{
				"amount":     truncate3(total),
				"remarks":    description,
				"meta":       datatypes.JSON(mustJSON(orderMeta)),
				"updated_at": now,
			}
			if dueAt != nil {
				updates["due_at"] = *dueAt
				updates["expired_at"] = *dueAt
			}
			if err := db.Model(&WalletOrderEntity{}).Where("id = ?", updated.ID).Updates(updates).Error; err != nil {
				return err
			}
			if err := db.Where("order_id = ?", updated.ID).Delete(&WalletOrderItemEntity{}).Error; err != nil {
				return err
			}
			for _, item := range items {
				desc := item.Description
				row := WalletOrderItemEntity{
					ID:                newID(),
					OrderID:           updated.ID,
					ProductIdentifier: "",
					Quantity:          1,
					UnitPrice:         item.Amount,
					Currency:          currency,
					Description:       &desc,
				}
				if err := db.Create(&row).Error; err != nil {
					return err
				}
			}
			return db.First(&updated, "id = ?", updated.ID).Error
		})
		if err != nil {
			return nil, false, err
		}
		view, err := s.invoiceView(ctx, &updated)
		return view, false, err
	}
	view, created, _, err := s.CreateInvoice(ctx, InvoiceInput{
		AppID:          in.AppID,
		PayerAccountID: in.PayerAccountID,
		Reference:      reference,
		Currency:       currency,
		Description:    description,
		DueAt:          dueAt,
		AutoCharge:     false,
		Metadata:       in.Metadata,
		Items:          items,
	})
	if err != nil {
		return nil, false, err
	}
	return view, created, nil
}

func normalizeInvoiceReferenceCurrency(reference, currency string) (string, string, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" || utf8.RuneCountInString(reference) > 128 {
		return "", "", fmt.Errorf("%w: reference must be 1-128 characters", ErrInvalidInvoice)
	}
	currency = strings.TrimSpace(currency)
	if currency == "" || utf8.RuneCountInString(currency) > 32 {
		return "", "", fmt.Errorf("%w: currency must be 1-32 characters", ErrInvalidInvoice)
	}
	return reference, currency, nil
}

func normalizeInvoiceItems(raw []InvoiceItemInput) ([]InvoiceItemInput, decimal.Decimal, error) {
	if len(raw) < 1 || len(raw) > 100 {
		return nil, decimal.Zero, fmt.Errorf("%w: items must contain 1-100 entries", ErrInvalidInvoice)
	}
	total := decimal.Zero
	items := make([]InvoiceItemInput, 0, len(raw))
	for _, item := range raw {
		desc := strings.TrimSpace(item.Description)
		if desc == "" || utf8.RuneCountInString(desc) > 500 {
			return nil, decimal.Zero, fmt.Errorf("%w: item description must be 1-500 characters", ErrInvalidInvoice)
		}
		if item.Amount.LessThanOrEqual(decimal.Zero) {
			return nil, decimal.Zero, fmt.Errorf("%w: item amount must be positive", ErrInvalidInvoice)
		}
		if !item.Amount.Truncate(3).Equal(item.Amount) {
			return nil, decimal.Zero, fmt.Errorf("%w: item amount supports at most 3 decimal places", ErrInvalidInvoice)
		}
		amount := item.Amount.Truncate(3)
		total = total.Add(amount)
		items = append(items, InvoiceItemInput{Description: desc, Amount: amount})
	}
	if total.LessThanOrEqual(decimal.Zero) {
		return nil, decimal.Zero, fmt.Errorf("%w: total must be positive", ErrInvalidInvoice)
	}
	return items, total, nil
}

func normalizeInvoiceDescription(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	text := strings.TrimSpace(*raw)
	if utf8.RuneCountInString(text) > 2000 {
		return nil, fmt.Errorf("%w: description must be at most 2000 characters", ErrInvalidInvoice)
	}
	if text == "" {
		return nil, nil
	}
	return &text, nil
}

func normalizeInvoiceMetadata(metadata map[string]any) (map[string]any, error) {
	if metadata == nil {
		return nil, nil
	}
	raw, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("%w: metadata must be JSON-encodable", ErrInvalidInvoice)
	}
	if len(raw) > 16*1024 {
		return nil, fmt.Errorf("%w: metadata must be at most 16 KiB", ErrInvalidInvoice)
	}
	return map[string]any{"invoice": metadata}, nil
}

// ChargeInvoice retries payment of an open invoice as its issuer app.
func (s *Service) ChargeInvoice(ctx context.Context, id, appID uuid.UUID) (*Invoice, string, error) {
	order, err := s.loadQueuedOrder(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if order.AppIdentifier == nil || *order.AppIdentifier != invoiceAppIdentifierPrefix+appID.String() {
		return nil, "", ErrInvoiceNotFound
	}
	if order.Status == OrderPaid {
		view, err := s.invoiceView(ctx, order)
		return view, "", err
	}
	if order.Status != OrderUnpaid {
		return nil, "", ErrInvoiceNotOpen
	}
	payerWallet, err := s.invoicePayerWallet(ctx, order)
	if err != nil {
		return nil, "", err
	}
	return s.attemptInvoicePayment(ctx, order.ID, payerWallet)
}

// PayInvoice pays an open invoice as its payer account.
func (s *Service) PayInvoice(ctx context.Context, id, payerAccountID uuid.UUID) (*Invoice, string, error) {
	order, err := s.loadQueuedOrder(ctx, id)
	if err != nil {
		return nil, "", err
	}
	payerWallet, err := s.invoicePayerWallet(ctx, order)
	if err != nil {
		return nil, "", err
	}
	if payerWallet.AccountID == nil || *payerWallet.AccountID != payerAccountID {
		return nil, "", ErrInvoiceNotFound
	}
	return s.attemptInvoicePayment(ctx, order.ID, payerWallet)
}

// VoidInvoice cancels an open invoice as its issuer app.
func (s *Service) VoidInvoice(ctx context.Context, id, appID uuid.UUID) (*Invoice, error) {
	var order WalletOrderEntity
	err := s.DB.WithContext(ctx).Transaction(func(db *gorm.DB) error {
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&order, "id = ? AND kind = ?", id, OrderKindQueued).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvoiceNotFound
			}
			return err
		}
		if order.AppIdentifier == nil || *order.AppIdentifier != invoiceAppIdentifierPrefix+appID.String() {
			return ErrInvoiceNotFound
		}
		if order.Status != OrderUnpaid {
			return ErrInvoiceNotOpen
		}
		now := time.Now().UTC()
		if err := db.Model(&WalletOrderEntity{}).Where("id = ?", order.ID).
			Updates(map[string]any{"status": OrderCancelled, "updated_at": now}).Error; err != nil {
			return err
		}
		order.Status = OrderCancelled
		order.UpdatedAt = now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.invoiceView(ctx, &order)
}

// GetInvoice loads one invoice by id.
func (s *Service) GetInvoice(ctx context.Context, id uuid.UUID) (*Invoice, error) {
	order, err := s.loadQueuedOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.invoiceView(ctx, order)
}

// ListInvoices lists queued invoices matching the filter, newest first.
func (s *Service) ListInvoices(ctx context.Context, f InvoiceFilter) ([]Invoice, int64, error) {
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	take := f.Take
	if take <= 0 {
		take = 50
	}
	if take > 100 {
		take = 100
	}

	var walletIDs []uuid.UUID
	if f.AccountID != nil {
		if err := s.DB.WithContext(ctx).Model(&WalletEntity{}).
			Where("account_id = ?", *f.AccountID).Pluck("id", &walletIDs).Error; err != nil {
			return nil, 0, err
		}
		if len(walletIDs) == 0 {
			return []Invoice{}, 0, nil
		}
	}
	status := ""
	if f.Status != nil {
		status = strings.ToLower(strings.TrimSpace(*f.Status))
	}
	currency := ""
	if f.Currency != nil {
		currency = strings.TrimSpace(*f.Currency)
	}

	query := func() *gorm.DB {
		q := s.DB.WithContext(ctx).Model(&WalletOrderEntity{}).Where("kind = ?", OrderKindQueued)
		if f.AccountID != nil {
			q = q.Where("payer_wallet_id IN ?", walletIDs)
		}
		if f.AppID != nil {
			q = q.Where("app_identifier = ?", invoiceAppIdentifierPrefix+f.AppID.String())
		}
		if currency != "" {
			q = q.Where("currency = ?", currency)
		}
		switch status {
		case "":
		case "open":
			q = q.Where("status = ?", OrderUnpaid)
		case "paid":
			q = q.Where("status = ?", OrderPaid)
		case "void":
			q = q.Where("(status = ? OR (status = ? AND transaction_id IS NULL))", OrderExpired, OrderCancelled)
		case "refunded":
			q = q.Where("status IN ? AND transaction_id IS NOT NULL", []int{OrderCancelled, OrderFinished})
		default:
			q = q.Where("1 = 0")
		}
		return q
	}

	var total int64
	if err := query().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []WalletOrderEntity
	if err := query().Order("created_at DESC").Offset(offset).Limit(take).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	itemsByOrder, err := s.invoiceItemsFor(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Invoice, 0, len(rows))
	for i := range rows {
		out = append(out, invoiceModel(&rows[i], itemsByOrder[rows[i].ID]))
	}
	return out, total, nil
}

// ── invoice helpers ────────────────────────────────────────────────────────

// resolveInvoicePayeeWallet returns the publisher's merchant payout wallet
// when one is configured. A nil result is valid: system-priced invoices pay
// to the system and simply leave the order without a payee wallet.
func (s *Service) resolveInvoicePayeeWallet(ctx context.Context, appID uuid.UUID) *uuid.UUID {
	if s.AppResolver == nil {
		return nil
	}
	publisherID, err := s.AppResolver.PublisherIDForApp(ctx, appID)
	if err != nil || publisherID == uuid.Nil {
		if err != nil && s.Log != nil {
			s.Log.Warn("invoice: resolving app publisher failed", "app", appID, "error", err)
		}
		return nil
	}
	merchant, err := s.GetMerchantByPublisher(ctx, publisherID)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) && s.Log != nil {
			s.Log.Warn("invoice: loading merchant failed", "publisher", publisherID, "error", err)
		}
		return nil
	}
	if merchant.PaymentWalletID == nil || *merchant.PaymentWalletID == uuid.Nil {
		return nil
	}
	var wallet WalletEntity
	if err := s.DB.WithContext(ctx).First(&wallet, "id = ?", *merchant.PaymentWalletID).Error; err != nil {
		if s.Log != nil {
			s.Log.Warn("invoice: merchant payout wallet missing", "merchant", merchant.ID, "wallet", *merchant.PaymentWalletID, "error", err)
		}
		return nil
	}
	return merchant.PaymentWalletID
}

func (s *Service) findInvoiceByReference(ctx context.Context, appIdentifier string, payerWalletID uuid.UUID, reference string) (*WalletOrderEntity, error) {
	var order WalletOrderEntity
	err := s.DB.WithContext(ctx).
		Where("app_identifier = ? AND payer_wallet_id = ? AND reference = ? AND kind = ?",
			appIdentifier, payerWalletID, reference, OrderKindQueued).
		Order("created_at ASC").
		First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &order, nil
}

func (s *Service) loadQueuedOrder(ctx context.Context, id uuid.UUID) (*WalletOrderEntity, error) {
	var order WalletOrderEntity
	if err := s.DB.WithContext(ctx).First(&order, "id = ? AND kind = ?", id, OrderKindQueued).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvoiceNotFound
		}
		return nil, err
	}
	return &order, nil
}

func (s *Service) invoicePayerWallet(ctx context.Context, order *WalletOrderEntity) (*WalletEntity, error) {
	if order == nil || order.PayerWalletID == nil {
		return nil, ErrInvoiceNotFound
	}
	var wallet WalletEntity
	if err := s.DB.WithContext(ctx).First(&wallet, "id = ?", *order.PayerWalletID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvoiceNotFound
		}
		return nil, err
	}
	return &wallet, nil
}

func (s *Service) attemptInvoicePayment(ctx context.Context, orderID uuid.UUID, payerWallet *WalletEntity) (*Invoice, string, error) {
	order, err := s.loadQueuedOrder(ctx, orderID)
	if err != nil {
		return nil, "", err
	}
	if order.Status == OrderPaid {
		view, err := s.invoiceView(ctx, order)
		return view, "", err
	}
	if order.Status != OrderUnpaid {
		return nil, "", ErrInvoiceNotOpen
	}
	if payerWallet == nil {
		return nil, "", ErrInvoiceNotFound
	}
	if _, err := s.PayOrder(ctx, order.ID, payerWallet); err != nil {
		if errors.Is(err, ErrInsufficientFunds) {
			view, viewErr := s.invoiceViewByID(ctx, order.ID)
			if viewErr != nil {
				return nil, "", viewErr
			}
			return view, "insufficient_funds", nil
		}
		return nil, "", err
	}
	view, err := s.invoiceViewByID(ctx, order.ID)
	if err != nil {
		return nil, "", err
	}
	return view, "", nil
}

func (s *Service) invoiceView(ctx context.Context, order *WalletOrderEntity) (*Invoice, error) {
	items, err := s.invoiceItemsFor(ctx, []WalletOrderEntity{*order})
	if err != nil {
		return nil, err
	}
	view := invoiceModel(order, items[order.ID])
	return &view, nil
}

func (s *Service) invoiceViewByID(ctx context.Context, id uuid.UUID) (*Invoice, error) {
	order, err := s.loadQueuedOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.invoiceView(ctx, order)
}

func (s *Service) invoiceItemsFor(ctx context.Context, orders []WalletOrderEntity) (map[uuid.UUID][]WalletOrderItemEntity, error) {
	out := make(map[uuid.UUID][]WalletOrderItemEntity, len(orders))
	if len(orders) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(orders))
	for i := range orders {
		ids = append(ids, orders[i].ID)
	}
	var items []WalletOrderItemEntity
	if err := s.DB.WithContext(ctx).Where("order_id IN ?", ids).
		Order("created_at ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		out[items[i].OrderID] = append(out[items[i].OrderID], items[i])
	}
	return out, nil
}

func invoiceModel(order *WalletOrderEntity, items []WalletOrderItemEntity) Invoice {
	appID := ""
	appIdentifier := ""
	if order.AppIdentifier != nil {
		appIdentifier = *order.AppIdentifier
		appID = strings.TrimPrefix(*order.AppIdentifier, invoiceAppIdentifierPrefix)
		if appID == appIdentifier {
			appID = ""
		}
	}
	out := Invoice{
		ID:            order.ID.String(),
		Reference:     derefString(order.Reference),
		Status:        invoiceStatus(order),
		Currency:      order.Currency,
		Amount:        order.Amount,
		Description:   order.Remarks,
		Items:         make([]InvoiceItem, 0, len(items)),
		AppID:         appID,
		AppIdentifier: appIdentifier,
		PayerWalletID: uuidValue(order.PayerWalletID),
		PayeeWalletID: uuidValue(order.PayeeWalletID),
		TransactionID: uuidPtrString(order.TransactionID),
		AutoCharge:    order.AutoCharge,
		DueAt:         timePointer(order.DueAt),
		CreatedAt:     timeValue(order.CreatedAt),
		UpdatedAt:     timeValue(order.UpdatedAt),
	}
	for _, item := range items {
		out.Items = append(out.Items, InvoiceItem{
			Description: derefString(item.Description),
			Amount:      item.UnitPrice,
		})
	}
	return out
}

func invoiceStatus(order *WalletOrderEntity) string {
	if order == nil {
		return "void"
	}
	switch order.Status {
	case OrderUnpaid:
		return "open"
	case OrderPaid:
		return "paid"
	case OrderCancelled:
		if order.TransactionID != nil {
			return "refunded"
		}
		return "void"
	case OrderFinished:
		if order.TransactionID != nil {
			return "refunded"
		}
		return "void"
	case OrderExpired:
		return "void"
	default:
		return "void"
	}
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func uuidValue(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func (s *Service) notifyInvoiceIssued(ctx context.Context, order *WalletOrderEntity, accountID uuid.UUID) {
	if order == nil {
		return
	}
	payload := map[string]any{
		"id":             order.ID.String(),
		"reference":      derefString(order.Reference),
		"amount":         order.Amount,
		"currency":       order.Currency,
		"status":         invoiceStatus(order),
		"app_identifier": derefString(order.AppIdentifier),
	}
	s.notifyAccount(ctx, &accountID, "wallet.invoice.issued", payload)
	s.notifyInvoiceTopic(ctx, accountID, order, "invoiceIssuedTitle", "invoiceIssuedBody")
}

// notifyInvoicePaid tells the payer that an invoice was paid. PayOrder calls
// this once after a newly paid invoice commits.
func (s *Service) notifyInvoicePaid(ctx context.Context, order *WalletOrderEntity, payerAccountID *uuid.UUID) {
	if order == nil || payerAccountID == nil {
		return
	}
	payload := map[string]any{
		"id":             order.ID.String(),
		"reference":      derefString(order.Reference),
		"amount":         order.Amount,
		"currency":       order.Currency,
		"status":         invoiceStatus(order),
		"transaction_id": uuidPtrString(order.TransactionID),
	}
	s.notifyAccount(ctx, payerAccountID, "wallet.invoice.paid", payload)
	s.notifyInvoiceTopic(ctx, *payerAccountID, order, "invoicePaidTitle", "invoicePaidBody")
}

func (s *Service) notifyInvoiceTopic(ctx context.Context, accountID uuid.UUID, order *WalletOrderEntity, titleKey, bodyKey string) {
	if s.Notifier == nil || order == nil {
		return
	}
	req := ports.NotificationRequest{
		Topic:    "wallets.invoices",
		Title:    s.Localize(ctx, accountID.String(), titleKey, nil),
		Subtitle: derefOrderRemarks(order.Remarks),
		Body: s.Localize(ctx, accountID.String(), bodyKey, map[string]string{
			"amount":   order.Amount.String(),
			"currency": s.CurrencyName(ctx, accountID.String(), order.Currency),
		}),
	}
	if err := s.Notifier.SendNotification(ctx, accountID.String(), req); err != nil {
		s.Log.Warn("invoice notification failed", "account", accountID, "order", order.ID, "error", err)
	}
}
