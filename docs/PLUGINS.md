# Writing a plugin

A plugin is a Go package that is compiled into the api and worker binaries. It
implements an interface from [`backend/pkg/plugin`](../backend/pkg/plugin) and
is listed in [`backend/plugins/plugins.go`](../backend/plugins/plugins.go).

There is no upload button and no loading at run time. WHCMS holds money and
server passwords, so code only gets in through a build that someone reviewed.
The official image contains every plugin that passed
[the review](#getting-a-plugin-into-the-official-image).

## Installing a plugin

An admin opens **Setup → Plugins** and presses **Install**. The plugin is already
in the build, so this needs no download, build or restart. A new site starts
without any plugin installed.

Uninstalling keeps the saved settings. Clients can no longer choose the gateway,
but a payment that already started is still checked and settled. A control panel
cannot be uninstalled while a server or product uses it.

## Payment gateway

Two examples ship with the project:
[`duitku`](../backend/plugins/duitku) and [`winpay`](../backend/plugins/winpay).
Copy the one closest to your gateway.

### 1. Describe it

```go
package acmepay

func Plugin() plugin.GatewayPlugin {
	return plugin.GatewayPlugin{
		ID:   "acmepay", // stored on every transaction: never change it
		Name: "Acme Pay",
		About: plugin.About{ // shown on Setup → Plugins
			Description: "Virtual accounts and QRIS through Acme Pay.",
			Author:      "Your name",
			URL:         "https://github.com/you/whcms-acmepay",
		},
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
variable while the setting is empty; its name starts with the plugin ID.

### 2. Implement four methods

| Method | What it does |
|---|---|
| `GetPaymentMethods(ctx, amount)` | Lists the channels that accept this amount, the most used first: the invoice page shows five and folds the rest. Return none, without an error, while the plugin is not configured. |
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
- Send every request through `host.Log`. WHCMS replaces the value of every
  `Secret` field with `[REDACTED]`, whatever name you log it under. It cannot know
  signatures and session tokens that you compute, so mask those with
  [`pkg/redact`](../backend/pkg/redact).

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
`{APP_BASE_URL}/api/v1/webhooks/acmepay`, or any path below it if the gateway
appends one; read the URL from `Host.CallbackURL`.

### 4. Test it

Start with the contract test. It runs your plugin against an API that fails in
several ways and reports forged webhooks that are accepted, broken answers that
are read as paid, and secrets in the log:

```go
func TestContract(t *testing.T) {
	plugintest.Gateway(t, Plugin(), "QRIS", func(apiURL string) plugin.Values {
		return plugin.Values{"merchant_id": "M1", "api_key": "test-key", "base_url": apiURL}
	})
}
```

The settings need a way to point the plugin at `apiURL`, such as the `base_url`
field that both examples have.

Then test what only you know, against an `httptest.Server`: a signature with
known values and each payment status. `make cover` includes `backend/plugins`. For a payment from order to paid, add your gateway to
[`mockserver`](../mockserver) and write a Playwright spec, as
`frontend/tests/e2e/payments-winpay.spec.ts` does.

## Control panel

[`cpanel`](../backend/plugins/cpanel) and
[`directadmin`](../backend/plugins/directadmin) are the examples.

```go
func Plugin() plugin.ServerPlugin {
	return plugin.ServerPlugin{
		ID:        "acmepanel", // stored on every server and product: never change it
		Name:      "Acme Panel",
		About:     plugin.About{ /* as for a gateway */ },
		Port:      8443, // used when the admin leaves the port blank
		ClientURL: func(host string) string { return "https://" + host + ":8443" },
		New:       func(h plugin.Host) plugin.ServerModule { return &panel{host: h} },
	}
}
```

Add it to `Servers()` in `plugins.go`. Once an admin installs it, the panel appears
in the server and product forms, and orders for its products are provisioned
through it. The contract test is one line: `plugintest.Server(t, Plugin())`.

`plugin.ServerModule` lists the methods. Five things to know:

- Every call gets a `ServerConfig` with the address and the decrypted login of
  one server. Keep no state per server in the plugin, except behind a lock.
- `PackageSpec.Limits` holds the limits of a configurable product. A key that is
  missing means the admin did not set it, and `plugin.Unlimited` means no cap.
  Skip the keys your panel does not have.
- Return a clear error. The admin reads it on the service page, and the job runs
  again later.
- `Host.SkipTLSVerify` is true when the operator accepts self-signed panel
  certificates.
- The login arrives with each call, so WHCMS cannot mask it in the log for you.
  Use [`pkg/redact`](../backend/pkg/redact); the contract test checks it.

`WHM Feature List` and `Template Package` on the product form belong to cPanel
and DirectAdmin. A panel cannot add its own fields to that form yet.

## Domain registrar

RDash is the only registrar and is not a plugin yet. `plugin.RegistrarModule` is
the interface it implements. If you need a second registrar, open an issue first:
the domain and order modules still name RDash directly.

## Events

An integration that only needs to know what happened, such as a chat
notification or an accounting export, does not have to be a Go plugin. Set two
variables for the api and the worker, and WHCMS posts every event to your URL:

```bash
EVENT_WEBHOOK_URL=https://hooks.example.com/whcms
EVENT_WEBHOOK_SECRET=<a long random string>
```

```json
{
  "id": 16853,
  "event": "invoice.paid",
  "entity": "invoice",
  "entity_id": 1880,
  "data": {"amount": 50000, "status": "paid", "gateway": "duitku"},
  "created_at": "2026-12-23T15:16:34.030646Z"
}
```

| Entity | Events |
|---|---|
| `user` | `client.registered` (the client ID is in `data.client_id`) |
| `client` | `client.created` (added by staff) |
| `order` | `order.created` |
| `invoice` | `invoice.created`, `invoice.paid`, `invoice.cancelled`, `invoice.refunded` |
| `service` | `service.activated`, `service.renewed`, `service.suspended`, `service.unsuspended`, `service.terminated` |
| `domain` | `domain.registered` (also a transfer in), `domain.renewed`, `domain.status_changed` |
| `ticket` | `ticket.created`, `ticket.replied` |

What the receiver has to do:

- **Check the signature.** `X-WHCMS-Signature` is the hex HMAC-SHA256 of
  `<X-WHCMS-Timestamp>.<raw body>` with your secret. Refuse an old timestamp, so
  that a captured request cannot be replayed.
- **Answer 2xx within 10 seconds.** Any other answer, a redirect included, is
  retried 5 times with growing pauses. After that the admin gets an alert email.
- **Expect duplicates and a mixed order.** Skip an `id` you have already handled,
  and sort by `id` when the order matters.

Every delivery is listed in the admin area under the integration logs as
`event_webhook`. The list of events is in
[`eventhook.go`](../backend/internal/integration/eventhook/eventhook.go): each
one is an audit log action, so a new event is one line there.

## Keeping a plugin in your own repository

`backend/pkg/plugin` can be imported from another Go module:

```bash
cd backend
go get github.com/you/whcms-acmepay
```

Import that package in `plugins.go` instead and build. Your module can import
everything below `backend/pkg`, but not `backend/internal`. Every release has a
`backend/vX.Y.Z` tag, so `go get github.com/tsdlamongan/whcms/backend@vX.Y.Z` in your
module pins the contract you built against. Before 1.0 the contract can change
between minor versions; the changelog names every change under "Plugins".

## Getting a plugin into the official image

Keep the plugin in your own public repository. Then open a pull request here with
the [plugin template](../.github/PULL_REQUEST_TEMPLATE/plugin.md): add
`?template=plugin.md&expand=1` to the address of the compare page. The pull request
changes three files: `plugins.go`, `go.mod` and `go.sum`. `go.sum` holds a checksum
of the exact code that was reviewed, so later changes in your repository reach
nobody until a new pull request raises the version.

A plugin is accepted when all of this is true:

- **A maintainer has read all of its code**, and the code of every dependency it
  adds. Few or no new dependencies make that possible.
- **It only talks to its own service**, through `Host`. It reads no environment
  variables or files, starts no processes and does not touch the database.
- **The contract test passes**, and there are tests for the signature and for every
  payment status.
- **It was tried on the real sandbox**, or on a real panel. Describe what you did
  and what happened. Sandboxes often differ from their documentation.
- **It has an open source licence** that allows us to ship it with WHCMS.
- **Someone answers for it.** Name a contact for bugs and security reports. A plugin
  without one can be taken out of a later release.

Every update goes through the same review. A security problem in a plugin is
reported as described in [SECURITY.md](../SECURITY.md), not in a public issue.
