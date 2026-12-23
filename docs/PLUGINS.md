# Writing a plugin

A plugin is a Go package that is compiled into the api and worker binaries. It
implements an interface from [`backend/pkg/plugin`](../backend/pkg/plugin) and
is listed in [`backend/plugins/plugins.go`](../backend/plugins/plugins.go).

There is no upload button and no loading at run time. WHCMS holds money and
server passwords, so code only gets in through a build that someone reviewed.

## Payment gateway

Two examples ship with the project:
[`internal/integration/duitku`](../backend/internal/integration/duitku) and
[`plugins/winpay`](../backend/plugins/winpay). Copy the one closest to your
gateway.

### 1. Describe it

```go
package acmepay

func Plugin() plugin.GatewayPlugin {
	return plugin.GatewayPlugin{
		ID:   "acmepay", // stored on every transaction: never change it
		Name: "Acme Pay",
		Fields: []plugin.Field{
			{Key: "merchant_id", Label: "Merchant ID", Required: true},
			{Key: "api_key", Label: "API Key", Required: true, Secret: true, Env: "ACMEPAY_API_KEY"},
		},
		New: func(h plugin.Host) plugin.PaymentGateway { return &gateway{host: h} },
	}
}
```

The ID is lowercase letters, digits and `_`, starts with a letter, and is not
`manual` or `credit`. The api refuses to start when two plugins share an ID.

`Fields` is all you write for configuration. WHCMS builds the form on
**Setup → Payment Gateways**, checks the input, encrypts `Secret` fields and
keeps them out of every response. A field with `Env` uses that environment
variable while the setting is empty.

### 2. Implement four methods

| Method | What it does |
|---|---|
| `GetPaymentMethods(ctx, amount)` | Lists the channels that accept this amount. Return none, without an error, while the plugin is not configured. |
| `CreateTransaction(ctx, req)` | Opens a payment. Fill `VANumber`, `QRString`, `QRImageURL` or `BankAccounts` to show it on the invoice page. With only a `PaymentURL`, the client is sent there. |
| `CheckTransaction(ctx, tx)` | Asks the gateway for the current status. `tx.Created` is what `CreateTransaction` returned for this order. |
| `ParseWebhook(ctx, r)` | Checks the signature and says which order the webhook is about. Return `plugin.ErrBadSignature` when the check fails. |

Rules that protect money:

- `CheckTransaction` is the only thing that marks an invoice paid. A webhook
  says "look at this order", and WHCMS then calls `CheckTransaction`. Never copy
  the status out of the webhook.
- Return an error when you are not sure. `02` (cancelled) closes the transaction;
  an error leaves it pending, and the worker checks it again every 10 minutes.
- Amounts are `int64` whole rupiah. `TxStatus.Amount` is what the client paid,
  and `Fee` is the part of it that the client paid as a fee.
- Call `host.Config(ctx)` in every method, so a new key works without a restart.
- Send every request through `host.Log`, without keys or signatures in it.

### 3. Register it

```go
// backend/plugins/plugins.go
func Gateways() []plugin.GatewayPlugin {
	return []plugin.GatewayPlugin{
		duitku.Plugin(),
		acmepay.Plugin(),
	}
}
```

The order in this list is the order clients see. No migration, route, admin page
or frontend change is needed. Webhooks arrive at
`{APP_BASE_URL}/api/v1/webhooks/acmepay`; read the URL from
`Host.CallbackURL`.

### 4. Test it

Test the adapter against an `httptest.Server`: a signature with known values, a
webhook with a wrong signature, and each status. `make cover` includes
`backend/plugins`. For a payment from order to paid, add your gateway to
[`mockserver`](../mockserver) and write a Playwright spec, as
`frontend/tests/e2e/payments-winpay.spec.ts` does.

## Keeping a plugin in your own repository

`backend/pkg/plugin` can be imported from another Go module:

```bash
cd backend
go get github.com/you/whcms-acmepay
```

Import that package in `plugins.go` instead and build. Before 1.0 the contract
can change between minor versions; the changelog names every change under
"Plugins".
