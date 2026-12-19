package wallet

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"src.solsynth.dev/sosys/lighthouse/shared/pkg/errs"

	"src.solsynth.dev/sosys/stargate/middleware"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/permission"
)

// Invoice HTTP routes: public custom-app billing plus the payer-facing views.
func registerInvoiceHTTP(api *gin.RouterGroup, d *Deps) {
	invoices := api.Group("/invoices")
	invoices.POST("", func(c *gin.Context) { createInvoiceHTTP(c, d) })
	invoices.GET("/issued", func(c *gin.Context) { listIssuedInvoicesHTTP(c, d) })
	invoices.GET("/mine", middleware.RequireAuth(), func(c *gin.Context) { listMyInvoicesHTTP(c, d) })
	invoices.GET("/mine/:id", middleware.RequireAuth(), func(c *gin.Context) { getMyInvoiceHTTP(c, d) })
	invoices.POST("/mine/:id/pay", middleware.RequireAuth(), func(c *gin.Context) { payMyInvoiceHTTP(c, d) })
	invoices.GET("/:id", func(c *gin.Context) { getInvoiceHTTP(c, d) })
	invoices.POST("/:id/charge", func(c *gin.Context) { chargeInvoiceHTTP(c, d) })
	invoices.POST("/:id/void", func(c *gin.Context) { voidInvoiceHTTP(c, d) })
}

// ── request/response DTOs ──────────────────────────────────────────────────

type invoiceCreateRequest struct {
	Reference   string               `json:"reference"`
	AccountID   *string              `json:"account_id"`
	Currency    string               `json:"currency"`
	Description *string              `json:"description"`
	DueAt       *model.Time          `json:"due_at"`
	AutoCharge  bool                 `json:"auto_charge"`
	Metadata    map[string]any       `json:"metadata"`
	Items       []invoiceItemRequest `json:"items"`
}

type invoiceItemRequest struct {
	Description string          `json:"description"`
	Amount      decimal.Decimal `json:"amount"`
}

type invoiceResponse struct {
	Invoice
	PaymentError string `json:"payment_error,omitempty"`
}

// ── handlers ───────────────────────────────────────────────────────────────

// POST /api/invoices
func createInvoiceHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	var req invoiceCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"body": {"Invalid request body."}}))
		return
	}
	requestedAccount, apiErr := invoiceRequestAccount(c, req.AccountID)
	if apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	auth, apiErr := authenticateInvoiceApp(c, d, requestedAccount)
	if apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	if auth.AccountID == nil {
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"account_id": {"account_id is required."}}))
		return
	}
	items := make([]InvoiceItemInput, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, InvoiceItemInput{Description: item.Description, Amount: item.Amount})
	}
	var dueAt *time.Time
	if req.DueAt != nil {
		value := req.DueAt.Time()
		dueAt = &value
	}
	invoice, created, paymentError, err := d.Service.CreateInvoice(ctx, InvoiceInput{
		AppID:          auth.AppID,
		PayerAccountID: *auth.AccountID,
		Reference:      req.Reference,
		Currency:       req.Currency,
		Description:    req.Description,
		DueAt:          dueAt,
		AutoCharge:     req.AutoCharge,
		Metadata:       req.Metadata,
		Items:          items,
	})
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeInvoice(c, status, invoice, paymentError)
}

// GET /api/invoices/issued
func listIssuedInvoicesHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	var requestedAccount *uuid.UUID
	if raw := strings.TrimSpace(c.Query("account_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"account_id": {"The value is not a valid account id."}}))
			return
		}
		requestedAccount = &parsed
	}
	auth, apiErr := authenticateInvoiceApp(c, d, requestedAccount)
	if apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	if auth.AccountID == nil {
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"account_id": {"account_id is required."}}))
		return
	}
	offset, take, ok := invoicePagination(c)
	if !ok {
		return
	}
	filter := InvoiceFilter{
		AccountID: auth.AccountID,
		AppID:     &auth.AppID,
		Currency:  orderQueryValue(c, "currency"),
		Status:    orderQueryValue(c, "status"),
		Offset:    offset,
		Take:      take,
	}
	invoices, total, err := d.Service.ListInvoices(ctx, filter)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	c.Header("X-Total", strconv.FormatInt(total, 10))
	c.JSON(http.StatusOK, invoices)
}

// GET /api/invoices/mine
func listMyInvoicesHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	accountID, ok := orderCurrentAccount(c)
	if !ok {
		return
	}
	offset, take, ok := invoicePagination(c)
	if !ok {
		return
	}
	filter := InvoiceFilter{
		AccountID: &accountID,
		Currency:  orderQueryValue(c, "currency"),
		Status:    orderQueryValue(c, "status"),
		Offset:    offset,
		Take:      take,
	}
	invoices, total, err := d.Service.ListInvoices(ctx, filter)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	c.Header("X-Total", strconv.FormatInt(total, 10))
	c.JSON(http.StatusOK, invoices)
}

// GET /api/invoices/mine/:id
func getMyInvoiceHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	accountID, ok := orderCurrentAccount(c)
	if !ok {
		return
	}
	invoiceID, ok := invoicePathID(c)
	if !ok {
		writeInvoiceError(c, ErrInvoiceNotFound)
		return
	}
	invoice, err := d.Service.GetInvoice(ctx, invoiceID)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	payerAccount, err := invoicePayerAccountID(ctx, d.Service, invoice)
	if err != nil || payerAccount != accountID {
		writeInvoiceError(c, ErrInvoiceNotFound)
		return
	}
	writeInvoice(c, http.StatusOK, invoice, "")
}

// POST /api/invoices/mine/:id/pay
func payMyInvoiceHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	accountID, ok := orderCurrentAccount(c)
	if !ok {
		return
	}
	invoiceID, ok := invoicePathID(c)
	if !ok {
		writeInvoiceError(c, ErrInvoiceNotFound)
		return
	}
	invoice, paymentError, err := d.Service.PayInvoice(ctx, invoiceID, accountID)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	if paymentError == "insufficient_funds" {
		c.JSON(http.StatusPaymentRequired, errs.New("WALLET_INVOICE_INSUFFICIENT_FUNDS", "Insufficient funds.", http.StatusPaymentRequired))
		return
	}
	writeInvoice(c, http.StatusOK, invoice, paymentError)
}

// GET /api/invoices/:id
func getInvoiceHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	auth, apiErr := authenticateInvoiceApp(c, d, nil)
	if apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	invoiceID, ok := invoicePathID(c)
	if !ok {
		writeInvoiceError(c, ErrInvoiceNotFound)
		return
	}
	invoice, err := d.Service.GetInvoice(ctx, invoiceID)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	if apiErr := authorizeInvoiceAppOnInvoice(c, d, auth, invoice); apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	writeInvoice(c, http.StatusOK, invoice, "")
}

// POST /api/invoices/:id/charge
func chargeInvoiceHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	auth, apiErr := authenticateInvoiceApp(c, d, nil)
	if apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	invoiceID, ok := invoicePathID(c)
	if !ok {
		writeInvoiceError(c, ErrInvoiceNotFound)
		return
	}
	invoice, err := d.Service.GetInvoice(ctx, invoiceID)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	if apiErr := authorizeInvoiceAppOnInvoice(c, d, auth, invoice); apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	charged, paymentError, err := d.Service.ChargeInvoice(ctx, invoiceID, auth.AppID)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	writeInvoice(c, http.StatusOK, charged, paymentError)
}

// POST /api/invoices/:id/void
func voidInvoiceHTTP(c *gin.Context, d *Deps) {
	ctx := c.Request.Context()
	auth, apiErr := authenticateInvoiceApp(c, d, nil)
	if apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	invoiceID, ok := invoicePathID(c)
	if !ok {
		writeInvoiceError(c, ErrInvoiceNotFound)
		return
	}
	invoice, err := d.Service.GetInvoice(ctx, invoiceID)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	if apiErr := authorizeInvoiceAppOnInvoice(c, d, auth, invoice); apiErr != nil {
		c.JSON(apiErr.Status, apiErr)
		return
	}
	voided, err := d.Service.VoidInvoice(ctx, invoiceID, auth.AppID)
	if err != nil {
		writeInvoiceError(c, err)
		return
	}
	writeInvoice(c, http.StatusOK, voided, "")
}

// ── auth helpers ───────────────────────────────────────────────────────────

type invoiceAppAuth struct {
	AppID         uuid.UUID
	AppIdentifier string
	AccountID     *uuid.UUID
	Basic         bool
}

// authenticateInvoiceApp resolves the calling custom app from an OAuth bearer
// session or HTTP Basic app credentials. requestedAccountID is the account the
// request names, when the route accepts one.
func authenticateInvoiceApp(c *gin.Context, d *Deps, requestedAccountID *uuid.UUID) (*invoiceAppAuth, *errs.ApiError) {
	ctx := c.Request.Context()
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.GetHeader("Authorization"))), "basic ") {
		username, password, ok := c.Request.BasicAuth()
		if !ok {
			return nil, errs.New("WALLET_INVOICE_INVALID_CLIENT", "Invalid client credentials.", http.StatusUnauthorized)
		}
		client := orderValidateClient(ctx, d, username, password)
		if client == nil {
			return nil, errs.New("WALLET_INVOICE_INVALID_CLIENT", "Invalid client credentials.", http.StatusUnauthorized)
		}
		appID, err := uuid.Parse(strings.TrimSpace(client.GetId()))
		if err != nil {
			return nil, errs.New("WALLET_INVOICE_INVALID_CLIENT", "Invalid client credentials.", http.StatusUnauthorized)
		}
		auth := &invoiceAppAuth{
			AppID:         appID,
			AppIdentifier: invoiceAppIdentifierPrefix + appID.String(),
			Basic:         true,
		}
		if requestedAccountID != nil {
			if apiErr := authorizeInvoiceAccount(c, d, auth, *requestedAccountID); apiErr != nil {
				return nil, apiErr
			}
			account := *requestedAccountID
			auth.AccountID = &account
		}
		return auth, nil
	}

	session := middleware.CurrentSession(ctx)
	if session == nil || session.Type != model.SessionTypeOAuth || session.AppId == nil || strings.TrimSpace(*session.AppId) == "" {
		return nil, errs.New("WALLET_INVOICE_APP_REQUIRED", "An authorized app is required.", http.StatusForbidden)
	}
	appID, err := uuid.Parse(strings.TrimSpace(*session.AppId))
	if err != nil {
		return nil, errs.New("WALLET_INVOICE_APP_REQUIRED", "An authorized app is required.", http.StatusForbidden)
	}
	accountRaw := strings.TrimSpace(session.AccountId)
	if accountRaw == "" {
		if user := middleware.CurrentUser(ctx); user != nil {
			accountRaw = user.Id
		}
	}
	accountID, err := uuid.Parse(accountRaw)
	if err != nil {
		return nil, errs.New("WALLET_INVOICE_SCOPE_REQUIRED", "The wallet.invoices permission is required.", http.StatusForbidden)
	}
	if requestedAccountID != nil && *requestedAccountID != accountID {
		return nil, errs.New("WALLET_INVOICE_SCOPE_REQUIRED", "account_id must match the session account.", http.StatusForbidden)
	}
	if !middleware.TokenScopeAllows(session.Scopes, permission.WalletInvoices) {
		return nil, invoiceScopeRequiredErr()
	}
	if !hasInvoicePermission(ctx, d, accountID) {
		return nil, invoiceScopeRequiredErr()
	}
	return &invoiceAppAuth{
		AppID:         appID,
		AppIdentifier: invoiceAppIdentifierPrefix + appID.String(),
		AccountID:     &accountID,
	}, nil
}

// authorizeInvoiceAccount enforces the durable Basic-credential grant: the
// account must have authorized the app with wallet.invoices and must still
// hold the permission.
func authorizeInvoiceAccount(c *gin.Context, d *Deps, auth *invoiceAppAuth, accountID uuid.UUID) *errs.ApiError {
	ctx := c.Request.Context()
	if d.AuthorizedApps == nil {
		return invoiceScopeRequiredErr()
	}
	scopes, err := d.AuthorizedApps.GetAuthorizedAppScopes(ctx, accountID.String(), auth.AppID.String())
	if err != nil {
		return invoiceScopeRequiredErr()
	}
	if !middleware.TokenScopeAllows(scopes, permission.WalletInvoices) {
		return invoiceScopeRequiredErr()
	}
	if !hasInvoicePermission(ctx, d, accountID) {
		return invoiceScopeRequiredErr()
	}
	return nil
}

func hasInvoicePermission(ctx context.Context, d *Deps, accountID uuid.UUID) bool {
	if d == nil || d.Perm == nil {
		return false
	}
	allowed, err := d.Perm.HasPermission(ctx, accountID, permission.WalletInvoices)
	return err == nil && allowed
}

// authorizeInvoiceAppOnInvoice checks issuer ownership, then the payer-side
// grant: OAuth sessions act only for their own account; Basic credentials need
// the payer's durable authorization for the app.
func authorizeInvoiceAppOnInvoice(c *gin.Context, d *Deps, auth *invoiceAppAuth, invoice *Invoice) *errs.ApiError {
	if invoice == nil || invoice.AppIdentifier != auth.AppIdentifier {
		return invoiceNotFoundErr()
	}
	payerAccount, err := invoicePayerAccountID(c.Request.Context(), d.Service, invoice)
	if err != nil {
		return invoiceNotFoundErr()
	}
	if auth.Basic {
		return authorizeInvoiceAccount(c, d, auth, payerAccount)
	}
	if auth.AccountID == nil || *auth.AccountID != payerAccount {
		return invoiceNotFoundErr()
	}
	return nil
}

func invoiceScopeRequiredErr() *errs.ApiError {
	return errs.New("WALLET_INVOICE_SCOPE_REQUIRED", "The wallet.invoices permission is required.", http.StatusForbidden)
}

func invoiceNotFoundErr() *errs.ApiError {
	return errs.New("WALLET_INVOICE_NOT_FOUND", "Invoice was not found.", http.StatusNotFound)
}

// ── request helpers ────────────────────────────────────────────────────────

func invoiceRequestAccount(c *gin.Context, raw *string) (*uuid.UUID, *errs.ApiError) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return nil, errs.Validation(map[string][]string{"account_id": {"The value is not a valid account id."}})
	}
	return &parsed, nil
}

func invoicePathID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return uuid.Nil, false
	}
	return id, true
}

func invoicePagination(c *gin.Context) (int, int, bool) {
	offset := 0
	if raw := c.Query("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"offset": {"The value is not a valid integer."}}))
			return 0, 0, false
		}
		offset = value
	}
	if offset < 0 {
		offset = 0
	}
	take := 50
	if raw := c.Query("take"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"take": {"The value is not a valid integer."}}))
			return 0, 0, false
		}
		take = value
	}
	if take < 1 {
		take = 1
	}
	if take > 100 {
		take = 100
	}
	return offset, take, true
}

func invoicePayerAccountID(ctx context.Context, svc *Service, invoice *Invoice) (uuid.UUID, error) {
	if invoice == nil {
		return uuid.Nil, ErrInvoiceNotFound
	}
	walletID, err := uuid.Parse(strings.TrimSpace(invoice.PayerWalletID))
	if err != nil {
		return uuid.Nil, ErrInvoiceNotFound
	}
	var wallet WalletEntity
	if err := svc.DB.WithContext(ctx).First(&wallet, "id = ?", walletID).Error; err != nil {
		return uuid.Nil, ErrInvoiceNotFound
	}
	if wallet.AccountID == nil {
		return uuid.Nil, ErrInvoiceNotFound
	}
	return *wallet.AccountID, nil
}

func writeInvoice(c *gin.Context, status int, invoice *Invoice, paymentError string) {
	if invoice == nil {
		c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to process invoice.", http.StatusInternalServerError))
		return
	}
	c.JSON(status, invoiceResponse{Invoice: *invoice, PaymentError: paymentError})
}

func writeInvoiceError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrInvalidInvoice):
		c.JSON(http.StatusBadRequest, errs.Validation(map[string][]string{"body": {err.Error()}}))
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusBadRequest, errs.New("WALLET_NOT_FOUND", "Wallet was not found.", http.StatusBadRequest))
	case errors.Is(err, ErrInvoiceNoPayee):
		c.JSON(http.StatusBadRequest, errs.New("WALLET_MERCHANT_NO_PAYOUT_WALLET", "The app merchant has no payout wallet.", http.StatusBadRequest))
	case errors.Is(err, ErrInvoiceNotFound):
		c.JSON(http.StatusNotFound, invoiceNotFoundErr())
	case errors.Is(err, ErrInvoiceNotOpen):
		c.JSON(http.StatusConflict, errs.New("WALLET_INVOICE_NOT_OPEN", "Invoice is not open.", http.StatusConflict))
	case errors.Is(err, ErrInsufficientFunds):
		c.JSON(http.StatusPaymentRequired, errs.New("WALLET_INVOICE_INSUFFICIENT_FUNDS", "Insufficient funds.", http.StatusPaymentRequired))
	default:
		c.JSON(http.StatusInternalServerError, errs.New("INTERNAL_ERROR", "Failed to process invoice.", http.StatusInternalServerError))
	}
}
