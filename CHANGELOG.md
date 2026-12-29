# Changelog

All notable changes to WHCMS are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow
[Semantic Versioning](https://semver.org/) once tagged releases begin.

## [Unreleased]

### Themes
- The client area can be themed: a folder in `frontend/src/themes`, chosen with
  `THEME` when the frontend is built. A dark theme, `midnight`, ships next to the
  default. See `docs/THEMES.md`.
- `docs/DESIGN.md` describes the project's own look and replaces the two specs
  that were written to copy WHMCS. The client stylesheet is now `client.css`.
- Darker badge, alert, default button and muted text colours in the client area,
  so that all text reaches a contrast of 4.5:1.
- The client area header shows the company name and logo from **Setup → General
  Settings**. `PUBLIC_APP_NAME` still wins when it is set. The setting
  `company.logo_key`, which was never shown, became `company.logo_url`.

### Plugins
- Payment gateways are plugins: one Go package that implements
  `backend/pkg/plugin` and one line in `backend/plugins/plugins.go`. The admin
  form, encrypted storage, webhook route and reconciliation come from the core.
  See `docs/PLUGINS.md`.
- **Breaking (API):** `GET /admin/gateways` returns a list of gateways with
  their fields, and `PUT /admin/gateways` became `PUT /admin/gateways/:id`.
  Saved Duitku settings and the webhook URL stay the same.
- **Setup → Plugins** in the admin installs and uninstalls the plugins that come
  with the build, without a restart. Existing sites keep Duitku, WinPay, cPanel and
  DirectAdmin installed. A new site starts without plugins, and a plugin you added
  to `plugins.go` yourself has to be installed once after this update.
- The integration log replaces the value of every `Secret` field with
  `[REDACTED]`, whatever name the plugin logs it under.
- `backend/pkg/plugin/plugintest` checks what every plugin has to get right, such as
  refusing forged webhooks. `docs/PLUGINS.md` explains how a plugin gets into the
  official image.
- Duitku, cPanel and DirectAdmin moved to `backend/plugins`. The invoice page folds
  the channel list of every gateway after the first five, not only Duitku's.
- New gateway plugin: WinPay (SNAP API) with QRIS and virtual accounts. Set it
  up on **Setup → Payment Gateways** and register
  `{APP_BASE_URL}/api/v1/webhooks/winpay` as the callback URL at WinPay.
- Control panels are plugins too: cPanel and DirectAdmin are registered in
  `plugins.go`, and a third panel needs no migration, route or frontend change.
  `GET /admin/server-modules` lists the installed panels.
- Event webhook: set `EVENT_WEBHOOK_URL` and `EVENT_WEBHOOK_SECRET` to receive
  signed events such as `invoice.paid` or `service.activated`. Domain
  registrations, renewals and status changes are now in the audit log too.
- A payment that stays unpaid for a day after it expired is closed as `expired`.
  A payment notification that arrives later still settles it.

### Domain registrations that fail
- The registrar gets phone numbers without spaces or dashes, which it refuses.
- A new client who orders several domains at once gets one registrar customer.
  Before, one of the domains could fail or a second customer appeared.
- A transfer needs its EPP code at checkout, and the domain has to be registered
  already. The cart now shows why an order was refused.
- When the reseller balance is too low, the admins are alerted at once and the job
  is retried for about 31 hours instead of being given up.
- The client gets an email when a registration or transfer could not be completed
  (template `domain_processing_failed`, migration `000036`).
- The admin domain page can start a registration or transfer again, with a new
  EPP code if needed, and offers the refund for cancelled domains too.
- The settings of a domain without dates, such as one that was never registered,
  can be saved again. The form answered "validation failed".

### Build
- A `v*` tag publishes the backend and frontend images to GHCR and creates the
  GitHub release.
- Go 1.26.12 is the new minimum. It fixes six vulnerabilities in the Go standard
  library, and CI now runs `govulncheck`.
- The GitHub release also contains Linux archives (amd64, arm64) with the `whcms`
  command, the API and the worker.

### Added
- `whcms`, a command that installs, updates, backs up, restores and removes the API
  and worker on a Linux server without Compose files to write, and
  `scripts/install.sh` to get it. The frontend is not part of it.
- Domain sniper (admin side): background hunts that keep trying to register a
  dropping domain until the registrar accepts it. A supervisor in the worker
  claims hunts under a Postgres lease (restart/second-worker safe), probes
  availability cheaply and bursts register calls inside the drop window,
  verifies ambiguous replies before retrying, pauses all hunts when the
  reseller credentials/balance fail, and refunds paid hunts that lose.
  Admin pages under `/admin/snipes`; new `snipe.*` settings, migrations
  `000025`/`000026`; mockserver gains `/mock/rdash/{script,attempts,fault,balance}`.
- Domain sniper (client side, paid up front): admin-priced plans
  (`/admin/snipes/plans`), a client area under `/snipes` with a live price
  breakdown, one invoice (service fee + domain price) whose payment starts
  the hunt, and refunds to account credit when a hunt ends without winning
  (domain price back, service fee kept; a payment that arrives after the
  hunt ended is credited back in full). Unpaid hunts are swept once their
  invoice is a day overdue. Client drop windows need both ends and are capped
  at 6 hours; the sniper accepts new paid hunts only while `snipe.max_active_global`
  (default 50) has room; refunds are held back until the registrar confirms the
  domain is not ours.
- Modular payment-gateway registry: Duitku config (incl. base URL) editable
  live from the admin, plus a manual bank-transfer gateway with
  admin-confirmed settlement; VA/QRIS instructions render inline and pending
  payments resume on reload instead of starting over.
- Global `_layout` email wrapper, redesigned default templates, and a
  synchronous admin "Send Test Email" (migration `000020`).
- Per-user email delivery history for clients (`/account/email-history`,
  migration `000021`).
- Billing: "Invoice Selected Items" and admin-initiated prorated upgrade
  invoices.
- Admin "Pending Module Actions" queue (view/retry/dismiss stuck provisioning
  and domain jobs) with a dashboard KPI card.
- Catalog: product duplication, per-product shell/CGI access and panel
  feature-set selection; provisioning reuses control-panel packages whose
  dynamic specs already match, and supports WHM reseller package-name
  prefixes.
- Orders: `on_order` products activate immediately without payment; checkout
  invoices with nothing due auto-settle without a gateway round-trip.
- `make tunnel` (cloudflared) to expose the local API for real gateway
  callbacks.
- Broader audit-log coverage across client and admin actions.
- Open-source scaffolding: MIT LICENSE, CONTRIBUTING, SECURITY policy,
  Code of Conduct, GitHub Actions CI (backend coverage gate, lint,
  frontend check/build, Playwright E2E), issue/PR templates, dependabot.
- golangci-lint configuration (`backend/.golangci.yml`) and `make lint`.
- Prettier configuration for the frontend (`npm run format`).
- `PANEL_TLS_INSECURE_SKIP_VERIFY` env var: cPanel/WHM and DirectAdmin TLS
  certificates are now **verified by default**, with an explicit opt-out for
  self-signed panels.
- Performance indexes migration (`000014`): invoice_items related lookup,
  admin list sorts (orders/domains/tickets), housekeeping prunes, domain
  renewal cron.
- Password reset/change now revokes every outstanding session
  (`RevokeAllForUser`).
- Baseline security headers on all BFF responses (X-Frame-Options, nosniff,
  Referrer-Policy, Permissions-Policy, frame-ancestors CSP, HSTS on HTTPS).
- Production compose: required `POSTGRES_PASSWORD`, optional Redis auth,
  log rotation, `stop_grace_period`, pinned RustFS version,
  `BODY_SIZE_LIMIT` for uploads through the BFF.

### Changed
- Repository structure: `PRD.md`, `DESIGN.md`, and `DESIGN-FRONT.md` moved
  from the repo root into `docs/`.
- SMTP mailer hardened for real-world providers (implicit-TLS port 465,
  STARTTLS/auth negotiation, HELO hostname).
- Client profile: address fields persist correctly and province is required
  (registrar contact requirements).
- RDash: an existing customer is reused by email instead of erroring on
  duplicate registration.
- Production startup refuses publicly-known dev `JWT_SECRET` /
  `APP_ENCRYPTION_KEY` values.
- Several SvelteKit `load` functions now fetch independent data concurrently.
- `scripts/e2e-up.sh` generates per-checkout secrets, preflights required
  services, and installs frontend dependencies when missing.
- Tooling: the root `Makefile` is now the only one (`backend/Makefile` is
  gone) with `up`, `down`, `cover`, `lint`, `format`, `test` and `help`
  (plus `e2e`, `tunnel`, `hooks`). `make up` is a dev server — api, worker
  and frontend from `.env`, killing whatever holds their ports; `make down`
  stops it and clears leftovers. The old `make test-backend` / `make
  test-frontend` / `scripts/e2e-up.sh` / `scripts/e2e-down.sh` are replaced by
  `make cover` / `make e2e` and `scripts/stack.sh`.
- Config is split into two root env files: `.env` (dev, used by `make up`) and
  `.env.testing` (mocked; used by cover/lint/test/e2e, created from
  `.env.testing.example` on first use). `backend/.env` and `frontend/.env` are
  superseded by the root `.env`. The test stack now has its own Redis DB
  (13) and S3 bucket (`whmcs-e2e`), so it can no longer share queues with a
  dev worker.
- `make lint` now covers the frontend too (prettier + svelte-check) and
  `make format` formats both sides.

### Fixed
- Ticket attachments download again when the storage endpoint is not reachable from
  the browser: the API streams the file instead of redirecting to storage.
- Staff permissions: every module after the catalog also asked for the
  `products` permission, so staff without it got 403 on orders, invoices,
  servers, domains and tickets. Each permission now covers its own module only.
- Security: the `/install` wizard needs a setup code that is printed in the API
  log. Before, anyone who reached a fresh instance first could create the admin
  account or point it at their own database.
- Payments: a gateway that is down no longer hides the other payment methods.
  Duitku credentials are optional; without them its methods are not offered.
- Payments: money that arrives for an invoice that is already paid, refunded or
  cancelled is no longer dropped. It is booked as client credit (transaction
  status `credited`, migration `000029`) and the admin is alerted. After the
  upgrade the reconcile job also credits older payments of this kind that were
  still pending.
- Provisioning: account creation is idempotent; username collisions and
  reserved-username rejections retry with a fresh candidate; DirectAdmin
  account creation sends the server IP and tolerates DA's no-error-key
  package dumps.
- E2E infrastructure can no longer silently target a real database, and
  teardown sweeps orphaned dev workers.
- `.env` parsing strips trailing comments.

### Removed
- Committed `backend/seed` build artifact (13.7 MB) — untracked and ignored.
