# Wallet invoices

Public custom apps can issue an invoice to a user and collect it from the
user's primary wallet. An invoice is an order in the wallet ledger with its own
kind, public view, and paid notification, and it uses the normal order
transaction and merchant settlement path.

## App setup and authorization

Before an app can issue invoices:

1. The Develop custom app must list `wallet.invoices` in its OAuth
   `allowedScopes`.
2. The app's publisher must have a merchant with a payout wallet. Invoice
   callers cannot choose the payee wallet; an app without a payout wallet gets
   `WALLET_MERCHANT_NO_PAYOUT_WALLET`.
3. Every billed account must hold the `wallet.invoices` permission (the seeded
   `default` group grants it to every account; administrators may restrict it
   per account).

The OAuth scope or an authorized-app scope is a filter over the account's
permission, never a grant. An account's app authorization is also durable: with
HTTP Basic app credentials the app may continue to bill that account after its
OAuth access token expires, and billing stops immediately after the user
revokes the authorized app.

The app identity and payee wallet always come from the authenticated app,
never from a request field.

## Authentication

### OAuth bearer (user-authorized app)

Use the OAuth access token obtained from an app authorization that includes
`wallet.invoices`. The payer is the token's session account and the app is the
session's app. A request body or query may include `account_id`, but it must
equal the session account.

```http
POST /api/invoices HTTP/1.1
Host: stargate.example
Authorization: Bearer <oauth-access-token>
Content-Type: application/json
```

### HTTP Basic (client credentials)

Use the Develop app slug as the username and the app secret as the password.
The payer account must be named with `account_id` in the request body
(`POST /api/invoices`) or query (`GET /api/invoices/issued`); on invoice `id`
routes it comes from the invoice's payer wallet. The account must have
authorized the app with an authorized-app scope covering `wallet.invoices`
and must still hold the `wallet.invoices` permission.

```http
POST /api/invoices HTTP/1.1
Host: stargate.example
Authorization: Basic base64(clientId:clientSecret)
Content-Type: application/json

{
  "reference": "persona-usage-01J...",
  "account_id": "00000000-0000-0000-0000-000000000000",
  "currency": "golds",
  "items": [{"description": "generation (openai/gpt-4o)", "amount": 1.25}]
}
```

### User routes

`GET /api/invoices/mine`, `GET /api/invoices/mine/:id` and
`POST /api/invoices/mine/:id/pay` authenticate the signed-in account with the
normal user bearer session.

## Routes

| Route | Auth | Purpose |
|---|---|---|
| `POST /api/invoices` | app auth (OAuth bearer or Basic) | Create an invoice; `201` when created, `200` on an idempotent replay |
| `GET /api/invoices/issued` | app auth | List invoices issued by this app for the payer account; supports `account_id`, `status`, `currency`, `offset`, `take`; returns `X-Total` |
| `GET /api/invoices/:id` | app auth | Get one invoice issued by this app |
| `POST /api/invoices/:id/charge` | app auth | Retry payment on an open invoice (already-paid returns the paid view) |
| `POST /api/invoices/:id/void` | app auth | Void an open invoice |
| `GET /api/invoices/mine` | user auth | List invoices payable by the signed-in account; supports `status`, `currency`, `offset`, `take`; returns `X-Total` |
| `GET /api/invoices/mine/:id` | user auth | Get one own invoice |
| `POST /api/invoices/mine/:id/pay` | user auth | Pay an own open invoice from its reserved payer wallet |

Pagination defaults to `offset=0`, `take=50`, with `take` capped at `100`.

## Fleet-internal gRPC

First-party fleet services such as Persona metered billing use the mTLS gRPC
contract `proto.DyInvoiceService` on Stargate instead of HTTP Basic:

- `CreateInvoice(DyCreateInvoiceRequest) returns (DyInvoiceResponse)` accepts
  `app_id`, `account_id`, `reference`, `currency`, optional `description`,
  optional `due_at`, `auto_charge`, optional `metadata` (JSON object bytes),
  and `items` (`description`, `amount`). It is idempotent by
  `(app_id, account_id, reference)` and reports insufficient funds as
  `payment_error = "insufficient_funds"` without failing the call.
- `SyncInvoice(DySyncInvoiceRequest) returns (DyInvoiceResponse)` creates an
  invoice or updates the open one in place for the same
  `(app_id, account_id, reference)`. It accepts the same item, description,
  due-date, and metadata fields without charging; a paid or void invoice is
  returned unchanged so the issuer can reconcile its local state.
- `ChargeInvoice(DyChargeInvoiceRequest) returns (DyInvoiceResponse)` accepts
  `app_id` and `invoice_id`, retries an open invoice, and returns the paid view
  for an already-paid invoice.

The caller identifies the issuing app, but Stargate still enforces the payer's
durable authorized-app grant for the `wallet.invoices` scope and the account's
`wallet.invoices` permission on every gRPC call. The transport uses the fleet
mTLS client certificate and CA bundle from `[grpc]`, so no app secret or HTTP
endpoint is configured for Persona's inter-service calls.

## Create request

```json
{
  "reference": "persona-usage-01J...",
  "account_id": "uuid (required for Basic, optional/equal for OAuth)",
  "currency": "golds",
  "description": "Persona usage",
  "due_at": "2026-12-31T00:00:00Z",
  "auto_charge": true,
  "metadata": {"any": "json"},
  "items": [{"description": "generation (openai/gpt-4o)", "amount": 1.25}]
}
```

Validation rules:

- `reference`: required, trimmed, 1–128 characters.
- `currency`: required, trimmed, 1–32 characters.
- `items`: 1–100 entries. Each item needs a non-empty description (at most
  500 characters) and a positive amount with at most 3 decimal places. The
  total must be positive.
- `description`: optional, at most 2000 characters.
- `metadata`: optional JSON object, at most 16 KiB.
- `auto_charge` defaults to `false`; only `true` attempts an immediate debit.

Invalid input returns HTTP `400` with the standard validation error.

## Invoice response

```json
{
  "id": "uuid",
  "reference": "persona-usage-01J...",
  "status": "open",
  "currency": "golds",
  "amount": 1.25,
  "description": "Persona usage",
  "items": [{"description": "generation (openai/gpt-4o)", "amount": 1.25}],
  "app_id": "uuid",
  "app_identifier": "developer.app:uuid",
  "payer_wallet_id": "uuid",
  "payee_wallet_id": "uuid",
  "transaction_id": null,
  "auto_charge": true,
  "due_at": "2026-12-31T00:00:00Z",
  "created_at": "2026-12-19T00:00:00Z",
  "updated_at": "2026-12-19T00:00:00Z",
  "payment_error": "insufficient_funds"
}
```

`payment_error` is present only when an auto-charge or app charge attempt could
not collect the invoice (`"insufficient_funds"`). The invoice stays `open` and
can be retried later. For the user pay route, insufficient funds is instead an
HTTP `402` error with code `WALLET_INVOICE_INSUFFICIENT_FUNDS`.

Status values:

| Status | Meaning |
|---|---|
| `open` | Issued and not yet paid |
| `paid` | Paid (one transaction; the payer wallet was debited) |
| `void` | Cancelled by the issuer, or an expired order (invoices do not expire at `due_at`; see below) |
| `refunded` | A paid order with its transaction reversed (no public refund route is exposed for invoices) |

`due_at` is informational to Stargate. Invoices do not expire when `due_at`
passes, and the background order-expiration job and the payment path ignore the
internal expiry column for invoice rows. The issuing app decides when to
attempt collection at the due date (Persona's daily pass calls `ChargeInvoice`),
so an unpaid invoice remains open until the user pays or the issuer settles it.

## Idempotency and concurrency

The `(app, payer account, reference)` tuple identifies one invoice:

- Repeating `POST /api/invoices` with the same `reference` for the same app
  and payer returns the first invoice (`200`) even if the new body differs.
  Only the first request's items, currency, and metadata are stored.
- A replay with `auto_charge: true` retries payment while the invoice is still
  `open`; replaying a `paid` or `void` invoice returns it unchanged.
- Concurrent creates with the same reference produce one invoice row.
- Concurrent charges on one invoice produce one transaction and one merchant
  settlement. Later attempts see the paid invoice and return it without a
  second charge.
- A failed debit (insufficient funds) rolls back the payment attempt and
  leaves the invoice open.

## Notifications

New invoices emit `wallet.invoice.issued` and a `wallets.invoices` topic
notification ("New Invoice"). Newly paid invoices emit `wallet.invoice.paid`
and a `wallets.invoices` topic notification ("Invoice Paid"). Invoice payments
do not run purchase-order hooks, publish the purchase `PaymentOrderEvent`, or
send the `wallets.orders.paid` notification.

## Errors

| HTTP | Code | When |
|---|---|---|
| 400 | validation error | Malformed JSON or invalid invoice fields |
| 400 | `WALLET_NOT_FOUND` | The payer account has no wallet |
| 400 | `WALLET_MERCHANT_NO_PAYOUT_WALLET` | The app has no developer, merchant, or merchant payout wallet |
| 401 | `WALLET_INVOICE_INVALID_CLIENT` | Invalid Basic app credentials |
| 402 | `WALLET_INVOICE_INSUFFICIENT_FUNDS` | User-initiated payment fails for insufficient funds |
| 403 | `WALLET_INVOICE_APP_REQUIRED` | App route called without an OAuth app session or Basic credentials |
| 403 | `WALLET_INVOICE_SCOPE_REQUIRED` | Missing token/authorized-app scope or missing `wallet.invoices` account permission |
| 404 | `WALLET_INVOICE_NOT_FOUND` | Missing invoice, wrong issuer app, or wrong payer account |
| 409 | `WALLET_INVOICE_NOT_OPEN` | Paying, charging, or voiding a void/refunded invoice, or re-voiding |
