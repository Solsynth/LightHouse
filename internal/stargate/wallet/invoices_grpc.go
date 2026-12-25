package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/stargate/middleware"
	"src.solsynth.dev/sosys/stargate/model"
	"src.solsynth.dev/sosys/stargate/permission"
)

// dyInvoiceGRPC serves DyInvoiceService for trusted fleet callers over mTLS.
// The caller identifies the invoice issuer app; Stargate still enforces the
// payer's durable app authorization and wallet.invoices permission.
type dyInvoiceGRPC struct {
	gen.UnimplementedDyInvoiceServiceServer
	d *Deps
}

func (s *dyInvoiceGRPC) CreateInvoice(ctx context.Context, req *gen.DyCreateInvoiceRequest) (*gen.DyInvoiceResponse, error) {
	appID, err := grpcParseUUID(req.GetAppId(), "app_id")
	if err != nil {
		return nil, err
	}
	accountID, err := grpcParseUUID(req.GetAccountId(), "account_id")
	if err != nil {
		return nil, err
	}
	if err := authorizeInvoiceGRPCAccount(ctx, s.d, accountID, appID); err != nil {
		return nil, err
	}

	var metadata map[string]any
	if len(req.GetMetadata()) > 0 {
		if err := json.Unmarshal(req.GetMetadata(), &metadata); err != nil {
			return nil, status.Error(codes.InvalidArgument, "metadata must be a JSON object")
		}
	}
	items := make([]InvoiceItemInput, 0, len(req.GetItems()))
	for _, item := range req.GetItems() {
		if item == nil {
			continue
		}
		amount, parseErr := grpcParseDecimal(item.GetAmount(), "items.amount")
		if parseErr != nil {
			return nil, parseErr
		}
		items = append(items, InvoiceItemInput{Description: item.GetDescription(), Amount: amount})
	}
	var dueAt *time.Time
	if req.GetDueAt() != nil {
		value := req.GetDueAt().AsTime().UTC()
		dueAt = &value
	}
	var description *string
	if req.Description != nil {
		value := *req.Description
		description = &value
	}

	invoice, created, paymentError, err := s.d.Service.CreateInvoice(ctx, InvoiceInput{
		AppID:          appID,
		PayerAccountID: accountID,
		Reference:      req.GetReference(),
		Currency:       req.GetCurrency(),
		Description:    description,
		DueAt:          dueAt,
		AutoCharge:     req.GetAutoCharge(),
		Metadata:       metadata,
		Items:          items,
	})
	if err != nil {
		return nil, invoiceGRPCError(err)
	}
	return grpcInvoiceResponse(invoice, paymentError, created), nil
}

func (s *dyInvoiceGRPC) SyncInvoice(ctx context.Context, req *gen.DySyncInvoiceRequest) (*gen.DyInvoiceResponse, error) {
	appID, err := grpcParseUUID(req.GetAppId(), "app_id")
	if err != nil {
		return nil, err
	}
	accountID, err := grpcParseUUID(req.GetAccountId(), "account_id")
	if err != nil {
		return nil, err
	}
	if err := authorizeInvoiceGRPCAccount(ctx, s.d, accountID, appID); err != nil {
		return nil, err
	}

	var metadata map[string]any
	if len(req.GetMetadata()) > 0 {
		if err := json.Unmarshal(req.GetMetadata(), &metadata); err != nil {
			return nil, status.Error(codes.InvalidArgument, "metadata must be a JSON object")
		}
	}
	items := make([]InvoiceItemInput, 0, len(req.GetItems()))
	for _, item := range req.GetItems() {
		if item == nil {
			continue
		}
		amount, parseErr := grpcParseDecimal(item.GetAmount(), "items.amount")
		if parseErr != nil {
			return nil, parseErr
		}
		items = append(items, InvoiceItemInput{Description: item.GetDescription(), Amount: amount})
	}
	var dueAt *time.Time
	if req.GetDueAt() != nil {
		value := req.GetDueAt().AsTime().UTC()
		dueAt = &value
	}
	var description *string
	if req.Description != nil {
		value := *req.Description
		description = &value
	}

	invoice, created, err := s.d.Service.SyncInvoice(ctx, InvoiceInput{
		AppID:          appID,
		PayerAccountID: accountID,
		Reference:      req.GetReference(),
		Currency:       req.GetCurrency(),
		Description:    description,
		DueAt:          dueAt,
		Metadata:       metadata,
		Items:          items,
	})
	if err != nil {
		return nil, invoiceGRPCError(err)
	}
	return grpcInvoiceResponse(invoice, "", created), nil
}

func (s *dyInvoiceGRPC) ChargeInvoice(ctx context.Context, req *gen.DyChargeInvoiceRequest) (*gen.DyInvoiceResponse, error) {
	appID, err := grpcParseUUID(req.GetAppId(), "app_id")
	if err != nil {
		return nil, err
	}
	invoiceID, err := grpcParseUUID(req.GetInvoiceId(), "invoice_id")
	if err != nil {
		return nil, err
	}
	invoice, err := s.d.Service.GetInvoice(ctx, invoiceID)
	if err != nil {
		return nil, invoiceGRPCError(err)
	}
	if invoice.AppID != appID.String() {
		return nil, status.Error(codes.NotFound, "invoice was not found")
	}
	accountID, err := invoicePayerAccountID(ctx, s.d.Service, invoice)
	if err != nil {
		return nil, invoiceGRPCError(err)
	}
	if err := authorizeInvoiceGRPCAccount(ctx, s.d, accountID, appID); err != nil {
		return nil, err
	}
	charged, paymentError, err := s.d.Service.ChargeInvoice(ctx, invoiceID, appID)
	if err != nil {
		return nil, invoiceGRPCError(err)
	}
	return grpcInvoiceResponse(charged, paymentError, false), nil
}

func authorizeInvoiceGRPCAccount(ctx context.Context, d *Deps, accountID, appID uuid.UUID) error {
	if d == nil || d.AuthorizedApps == nil {
		return status.Error(codes.PermissionDenied, "wallet invoices are not authorized")
	}
	scopes, err := d.AuthorizedApps.GetAuthorizedAppScopes(ctx, accountID.String(), appID.String())
	if err != nil || !middleware.TokenScopeAllows(scopes, permission.WalletInvoices) {
		return status.Error(codes.PermissionDenied, "the wallet.invoices scope is required")
	}
	if d.Perm == nil {
		return status.Error(codes.PermissionDenied, "the wallet.invoices permission is required")
	}
	allowed, err := d.Perm.HasPermission(ctx, accountID, permission.WalletInvoices)
	if err != nil {
		return status.Error(codes.Internal, "permission check failed")
	}
	if !allowed {
		return status.Error(codes.PermissionDenied, "the wallet.invoices permission is required")
	}
	return nil
}

func invoiceGRPCError(err error) error {
	switch {
	case errors.Is(err, ErrInvalidInvoice):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrInvoiceNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, ErrInvoiceNotOpen):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return grpcError(err)
	}
}

func grpcInvoiceResponse(invoice *Invoice, paymentError string, created bool) *gen.DyInvoiceResponse {
	out := &gen.DyInvoiceResponse{Created: created}
	if invoice != nil {
		pb := &gen.DyInvoice{
			Id:            invoice.ID,
			Reference:     invoice.Reference,
			Status:        invoice.Status,
			Currency:      invoice.Currency,
			Amount:        invoice.Amount.String(),
			Description:   invoice.Description,
			AppId:         invoice.AppID,
			AppIdentifier: invoice.AppIdentifier,
			PayerWalletId: invoice.PayerWalletID,
			PayeeWalletId: invoice.PayeeWalletID,
			TransactionId: invoice.TransactionID,
			AutoCharge:    invoice.AutoCharge,
			DueAt:         grpcInvoiceTime(invoice.DueAt),
			CreatedAt:     grpcInvoiceTime(invoice.CreatedAt),
			UpdatedAt:     grpcInvoiceTime(invoice.UpdatedAt),
		}
		for _, item := range invoice.Items {
			pb.Items = append(pb.Items, &gen.DyInvoiceItem{
				Description: item.Description,
				Amount:      item.Amount.String(),
			})
		}
		out.Invoice = pb
	}
	if strings.TrimSpace(paymentError) != "" {
		value := paymentError
		out.PaymentError = &value
	}
	return out
}

func grpcInvoiceTime(value *model.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamppb.New(value.Time())
}
