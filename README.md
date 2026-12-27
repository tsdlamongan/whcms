# WHCMS

[![CI](https://github.com/tsdlamongan/whcms/actions/workflows/ci.yml/badge.svg)](https://github.com/tsdlamongan/whcms/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go)](backend/go.mod)
[![SvelteKit 3](https://img.shields.io/badge/SvelteKit-3-FF3E00?logo=svelte)](frontend/package.json)

**WHCMS** (Web Hosting Central Management System) is an **open-source,
WHMCS-style billing & automation platform** for hosting providers:
client management, product catalog, orders, invoicing (IDR), Duitku and WinPay payments,
automatic cPanel/DirectAdmin provisioning, RDash domain management, support
tickets, and familiar admin + client areas.

> Architecture contract: [`docs/CONTRACTS.md`](docs/CONTRACTS.md) · Product spec: [`docs/PRD.md`](docs/PRD.md) · Contributing: [`CONTRIBUTING.md`](CONTRIBUTING.md)

| Public storefront | Admin area |
|---|---|
| ![Public storefront](docs/screenshots/storefront.png) | ![Admin dashboard](docs/screenshots/admin-dashboard.png) |

## Features

- **Clients** — registration with email verification, profiles, sub-account contacts with per-area permissions, credit balance + ledger, admin impersonation.
- **Catalog** — product groups, per-cycle pricing with setup fees, configurable options with price deltas, panel resource specs, coupons, product duplication.
- **Orders** — storefront cart for hosting + domains, coupon validation, fraud limits, `on_payment` / `on_order` / `manual` activation.
- **Billing** — invoices with PDF and proforma mode, taxes, late fees, due reminders, prorated upgrades/downgrades, renewals, credit payments; IDR-only `int64` money.
- **Payments** — gateways are plugins, installed with one click in the admin ([`docs/PLUGINS.md`](docs/PLUGINS.md)): Duitku (inline VA/QRIS instructions, signature-verified webhook confirmed via Check Transaction, idempotent activation, resumable pending payments), WinPay (QRIS and virtual accounts) and manual bank transfer with admin confirmation.
- **Provisioning** — control panels are plugins; cPanel/WHM and DirectAdmin ship with it: create/suspend/unsuspend/terminate, package upgrades, panel SSO, username-collision handling, reseller package prefixes.
- **Domains** — search, register, transfer, and renew through the RDash registrar module; nameservers, EPP codes, registrant contacts, premium TLD pricing tiers.
- **Support** — departments, tickets with S3-stored attachments, internal notes, email notifications, per-client email delivery history.
- **Portal** — public knowledgebase with search, announcements, network status, and contact pages; client area themes ([`docs/THEMES.md`](docs/THEMES.md)).
- **Admin area** — WHMCS-style dashboard and KPI cards, revenue/orders/services reports with CSV export, audit + email + integration logs, stuck-job module queue, staff RBAC per module, live gateway/registrar configuration (AES-256-GCM at rest).
- **Ops** — asynq job queue with cron schedules, health probes, structured JSON logs, first-run `/install` wizard, a `whcms` CLI to install, update, back up and restore the API and worker on a bare Linux server, >90% enforced backend coverage, full Playwright E2E suite.

## Architecture

```mermaid
flowchart LR
    B[Browser] -->|SSR / form actions| FE["SvelteKit frontend (BFF)\n:3000 / dev :5173"]
    FE -->|Bearer JWT, server-side only| API["Go API (Fiber v3)\n:8080"]
    API --> PG[(PostgreSQL 18)]
    API --> RD[(Redis 7)]
    API --> S3[(RustFS / S3)]
    W["worker (asynq jobs + cron)"] --> PG
    W --> RD
    API -.->|integrations| EXT["Duitku · WinPay · WHM/cPanel · DirectAdmin · RDash · SMTP"]
    W -.-> EXT
    MOCK["mockserver :9090 (dev/E2E)"] -. mocks .-> EXT
```

## Stack

| Layer | Technology |
|---|---|
| API | Go ≥1.26, Fiber v3, pgx/v5 (raw SQL, no ORM) |
| Jobs / cron | asynq (Redis-backed queue + periodic scheduler), separate `worker` binary |
| Database | PostgreSQL 18, golang-migrate (auto-run on API startup) |
| Cache / queue / tokens | Redis 7 (key prefix `whmcs:`) |
| Object storage | RustFS (S3-compatible) via minio-go — invoice PDFs, ticket attachments |
| Frontend | SvelteKit 3 + Svelte 5 (runes), TypeScript, Tailwind CSS v4, adapter-node SSR |
| Auth | JWT (HS256) access 15m + rotating opaque refresh tokens in Redis, Argon2id, TOTP 2FA |
| Payments | Duitku, WinPay (plugins; signatures verified against the mockserver in tests) |
| Provisioning | cPanel/WHM + DirectAdmin modules |
| Domains | RDash registrar module |
| Testing | testify (>90% coverage gate), httptest, Playwright E2E, full mockserver |

Money is **IDR-only**, stored as `int64` whole rupiah.

## Repository layout

```
/backend        Go module "github.com/tsdlamongan/whcms/backend"
  /cmd/api        HTTP API server (runs migrations on startup)
  /cmd/worker     asynq worker + cron scheduler
  /cmd/seed       dev/E2E seeder
  /cmd/cli        `whcms` command for bare-metal installs
  /internal/...   domain, ports, services, repositories, integrations, transport, platform
  /migrations     golang-migrate SQL files
/frontend       SvelteKit 3 app (client area + admin area, BFF pattern)
/mockserver     Go module "github.com/tsdlamongan/whcms/mockserver" — mock Duitku/WinPay/WHM/DirectAdmin/RDash + mail capture (:9090)
/deploy         Dockerfiles, docker-compose.yml (dev), docker-compose.prod.yml, env-examples/
/docs           CONTRACTS.md (binding architecture contract), STACK.md, MODULES.md,
                WIRING.md, FRONTEND.md, E2E.md, RECONCILE.md, PRD.md (product spec),
                DESIGN.md (look of both areas), THEMES.md, PLUGINS.md
```

## Quickstart — local development

Prerequisites: Go ≥1.26, Node 22, and locally running PostgreSQL 18, Redis
(`:6379`), and an S3-compatible store on `:9000` (key/secret `rustfsadmin`,
bucket `whmcs`). If you don't run these natively yet:

```bash
# PostgreSQL role/database the tooling expects (default installs have no "root" role):
psql -d postgres -c "CREATE ROLE root LOGIN SUPERUSER PASSWORD 'postgres'"

# S3 store — RustFS (or swap in MinIO, same API):
docker run -d --name rustfs -p 9000:9000 \
  -e RUSTFS_ACCESS_KEY=rustfsadmin -e RUSTFS_SECRET_KEY=rustfsadmin \
  -v rustfsdata:/data rustfs/rustfs:latest
```

The `whmcs` Postgres database is your own **local** database
(`postgres://root:postgres@localhost:5432/whmcs`) — separate from the
disposable `whmcs_e2e` database that `make cover`/`make e2e`/`make test` use
for automated test runs, so running tests never resets or clobbers your local
data (see `docs/E2E.md` §3).

**New install?** Skip straight to step 2 without creating `.env` —
the frontend shows an installation wizard at `http://localhost:5173/install`
whenever required config is missing. The wizard asks for a setup code: `make up`
prints it, and it is in the API log on the line with `setup_code`.
It walks you through the database/Redis/RustFS/mail connection, writes
`.env` for you, and creates your first admin account.

```bash
# 1. Env (optional — skip this and use the /install wizard instead)
cp .env.example .env
#    → set APP_ENCRYPTION_KEY (openssl rand -base64 32) and JWT_SECRET.

# 2. Start the dev server: api (auto-migrates the DB) + worker + frontend
make up        # api :8080, frontend :5173 — logs in .stack/
make down      # stop it again
```

There are two env files at the repo root, and they never mix:

| File | Used by | What it points at |
|---|---|---|
| `.env` | `make up` | **Your** dev setup — real database, SMTP, payment gateway, … Not committed. |
| `.env.testing` | `make cover` / `lint` / `e2e` / `test` | Everything mocked: `whmcs_e2e` database, mockserver, its own Redis DB and S3 bucket. Created from [`.env.testing.example`](.env.testing.example) on first use. Not committed. |

`make up` starts the api and worker under [`air`](https://github.com/air-verse/air)
(live reload) when it is installed, and always kills whatever is listening on
the api/frontend ports first. `make down` stops everything, frees the ports and
clears leftovers (stray workers, the app's Redis cache and locks, built binaries).
The seeded admin login of the **test** stack is **`admin@e2e.test` /
`AdminE2E!2026`** (never reachable in a production deployment you seed yourself).

To run the pieces by hand instead (config is read from the root `.env` via `ENV_FILE`):

```bash
cd mockserver && go run .                        # optional: mocks of Duitku/WinPay/WHM/DA/RDash + mail capture on :9090
cd backend && ENV_FILE=../.env go run ./cmd/api  # auto-migrates the DB
cd backend && ENV_FILE=../.env go run ./cmd/worker
cd frontend && npm install && npm run dev        # http://localhost:5173 (API_URL defaults to :8080)
# Dev/demo data (admin+staff users, a cPanel/DirectAdmin server pair pointed at the mockserver,
# a shared_hosting product) — idempotent; only needed if you skipped the wizard's admin step:
cd backend && ../scripts/with-env.sh .env go run ./cmd/seed
```

Health probes: `GET :8080/healthz` (liveness), `GET :8080/readyz` (PG+Redis+S3).

## Quickstart — Docker Compose

Runs the entire stack in containers (own Postgres/Redis/RustFS — independent
of any services already on your host). From the repo root:

```bash
# Core stack: postgres, redis, rustfs, api, worker, frontend
docker compose -f deploy/docker-compose.yml up -d --build

# Dev stack incl. mockserver (api/worker default to mock integrations)
docker compose -f deploy/docker-compose.yml --profile dev up -d --build
```

- Frontend: http://localhost:3000 · API: http://localhost:8080 · Mockserver: http://localhost:9090
- RustFS publishes on host port 9000; override with `RUSTFS_HOST_PORT` if a
  local instance already uses it.
- Dev-only secret defaults are baked in; override via environment or an
  `.env` file next to the compose file.

## Bare-metal install (API and worker)

The `whcms` CLI installs the API and the worker as systemd services on a Linux
server, with Postgres, Redis and RustFS in Docker containers that listen on
localhost only:

```bash
curl -fsSL https://raw.githubusercontent.com/tsdlamongan/whcms/main/scripts/install.sh \
  | sudo bash -s -- --domain billing.example.com --email admin@example.com
```

[`scripts/install.sh`](scripts/install.sh) downloads the latest release, checks
it against `checksums.txt` and runs `whcms install`. That installs Docker with
`get.docker.com` when it is missing (install Docker yourself on distributions
that script does not support, such as Rocky and AlmaLinux), generates the
secrets, starts everything and creates the first admin. It asks for the admin
password; set `WHCMS_ADMIN_PASSWORD` and pass `--non-interactive` for scripts.
`WHCMS_VERSION` selects a release and `WHCMS_HOME` the install directory
(default `~/.whcms`).

**The frontend is not included.** Run it separately, for example from the
published image, with `API_URL` set to this API and `ORIGIN` to its own URL.

**Put TLS in front.** The API listens on all interfaces over plain HTTP. In
production, run a reverse proxy with a certificate in front of it (nginx, Caddy,
Traefik) and block the API port (default 8080) from outside in the firewall. The
installer writes `http://` addresses, so change these two in `config/whcms.env`
(in the install directory) to the public ones:

```bash
# Payment gateways send their callbacks here
APP_BASE_URL=https://api.example.com
# Links in emails and the return page after payment
FRONTEND_URL=https://billing.example.com
```

Then run `sudo systemctl restart whcms-api whcms-worker`, and set `ORIGIN` of the
frontend to the same address as `FRONTEND_URL`.

**Upgrade with `whcms update`.** It backs up the database first and goes back to
the previous binaries when the new version does not start. Running `install.sh`
again also replaces the binaries and keeps `config/whcms.env`, but makes no
backup.

Back up `config/whcms.env`: it holds `APP_ENCRYPTION_KEY`, without which the
encrypted values in the database are lost.

| Command (as root) | What it does |
|---|---|
| `whcms status [--json]` | Show the status of the services and containers |
| `whcms logs [--api\|--worker] [-f]` | Show the service logs |
| `whcms backup [--output <path>] [--no-storage]` | Save the database, configuration and stored files to a `.tar.gz` |
| `whcms restore --input <path>` | Replace the current data with a backup, also on a new server |
| `whcms update [--version <tag>] [--check]` | Back up the database and install a release; goes back to the previous binaries when the new version does not start |
| `whcms reset-admin --email <email>` | Set a new password for an admin or staff account |
| `whcms uninstall [--purge-data]` | Remove WHCMS but keep the data, configuration and backups; `--purge-data` deletes those too, after a second confirmation |

## Environment configuration

Full annotated lists live in [`deploy/env-examples/`](deploy/env-examples/). Key variables:

| Variable | Component | Description |
|---|---|---|
| `APP_ENV` / `APP_PORT` | api, worker | Environment name / API listen port (8080) |
| `APP_BASE_URL` | api | Public API URL (Duitku callback URLs are built from it) |
| `FRONTEND_URL` | api | Public frontend URL (email links, payment return URL) |
| `JWT_SECRET` | api | HS256 access-token signing key |
| `APP_ENCRYPTION_KEY` | api, worker | base64 32-byte AES-256-GCM key for at-rest secrets |
| `DATABASE_URL` | api, worker | PostgreSQL DSN |
| `REDIS_ADDR` / `REDIS_PASSWORD` / `REDIS_DB` | api, worker | Redis connection |
| `RUSTFS_ENDPOINT` / `RUSTFS_ACCESS_KEY` / `RUSTFS_SECRET_KEY` / `RUSTFS_BUCKET` / `RUSTFS_USE_SSL` | api, worker | S3 object storage |
| `DUITKU_MERCHANT_CODE` / `DUITKU_API_KEY` / `DUITKU_ENV` / `DUITKU_BASE_URL` | api, worker | Payment gateway (`DUITKU_BASE_URL` empty → derived from env; point to mockserver in dev) |
| `RDASH_RESELLER_ID` / `RDASH_API_KEY` / `RDASH_BASE_URL` | api, worker | Domain registrar |
| `MAIL_DRIVER` (`log`\|`smtp`\|`http`) + `SMTP_*` / `MAIL_HTTP_URL` | api, worker | Outbound mail |
| `WORKER_CONCURRENCY` | worker | asynq concurrency (default 10) |
| `ADMIN_ALERT_EMAIL` | worker | Recipient for permanent job-failure alerts |
| `EVENT_WEBHOOK_URL` / `EVENT_WEBHOOK_SECRET` | api, worker | Signed business events to your own endpoint ([`docs/PLUGINS.md`](docs/PLUGINS.md)) |
| `API_URL` | frontend | Server-side Go API base URL (BFF) |
| `PUBLIC_APP_NAME` | frontend | Overrides the company name from **Setup → General Settings** |
| `THEME` | frontend (build) | Client area theme, a folder in `frontend/src/themes` ([`docs/THEMES.md`](docs/THEMES.md)) |
| `PORT` / `ORIGIN` or `PROTOCOL_HEADER`+`HOST_HEADER` | frontend | adapter-node listen port / origin handling behind a proxy |

Most module secrets (SMTP, CAPTCHA, …) come from env **only**. The two
exceptions are the payment gateway keys and the RDash registrar API key: they may also
be set live from the admin settings UI, stored **AES-256-GCM-encrypted** in
the database (never echoed back by any endpoint), with the env vars as
fallback for whichever field is left blank — see `docs/CONTRACTS.md` §10–§11.

## Testing

Everything runs through the one root `Makefile` (`make help` lists the targets):

| Command | What it does |
|---|---|
| `make up` | Start the dev server (api + worker + frontend) with `.env`; kills anything on its ports first. |
| `make down` | Stop it: kill the processes, free the ports, clear the app's Redis cache/locks and other leftovers. |
| `make cover` | Backend build + vet + tests **with coverage, enforcing the >90% gate** (`.env.testing`). Needs Postgres/Redis/S3 running; creates and migrates the test DB and starts the mockserver itself. |
| `make lint` | gofmt, `go vet`, golangci-lint, prettier and svelte-check (`.env.testing`). |
| `make format` | Auto-format: gofmt (backend, mockserver) + prettier (frontend). |
| `make test` | `lint`, then `cover`, then the Playwright e2e suite (`.env.testing`). |
| `make e2e` | Only the Playwright suite, on a fresh mocked stack it starts and stops itself. Filter with `SPEC=<file>`, or run a slice with `SHARD=1/3`. |
| `make help` | List the commands. |

`make test` / `make e2e` start their own stack on the ports the specs hardcode
(api `8080`, frontend `5173`, mockserver `9090`), so a dev server from `make up`
is stopped to make room.

### Backend coverage obligation — >90% (mandatory)

Per the quality gate in [`docs/CONTRACTS.md`](docs/CONTRACTS.md) §14, **total statement
coverage over `internal/...` + `pkg/...` must stay above 90%.** `make cover`
measures it and **fails if it drops below the threshold** (override with
`make cover COVERAGE_MIN=95`). Every new exported function needs tests; open
`backend/coverage.html` to find uncovered lines.

Because the repository layer is exercised by `//go:build integration` tests against a
real PostgreSQL, the gate runs the **full** suite (unit + integration) — which is why
`make cover` needs a running database (it creates and migrates `whmcs_e2e` for you).
A unit-only `go test` run does **not** reach 90% on its own.

Underlying commands, if you need them directly (`scripts/with-env.sh` loads an env file first):

```bash
cd frontend && npm run check    # svelte-check (type/a11y)
cd frontend && npm run build    # production build
cd backend && ../scripts/with-env.sh .env.testing go test ./internal/modules/billing/...   # one package
cd backend && ../scripts/with-env.sh .env go run ./cmd/migrate up                          # manual migration of your dev DB
```

## Deploying to Coolify / Dokploy

Both platforms import the compose file directly (PRD §14.3):

1. **Images**: each `v*` tag publishes them to GHCR
   ([`release.yml`](.github/workflows/release.yml)). Use
   `REGISTRY=ghcr.io/tsdlamongan/whcms` and `TAG=<version without the v>`. To
   ship your own theme or plugin, build `deploy/Dockerfile.backend` and
   `deploy/Dockerfile.frontend` with the repo root as context and push them to
   your registry as `<registry>/backend:<tag>` and `<registry>/frontend:<tag>`.
2. **Create the app** in Coolify/Dokploy from this repo using
   `deploy/docker-compose.prod.yml` (Docker Compose build pack).
3. **Set secrets** in the platform UI (referenced by name, never committed):
   `REGISTRY`, `TAG`, `APP_BASE_URL`, `FRONTEND_URL`, `JWT_SECRET`,
   `APP_ENCRYPTION_KEY`, `RUSTFS_ACCESS_KEY`, `RUSTFS_SECRET_KEY`,
   `ADMIN_ALERT_EMAIL`, `POSTGRES_PASSWORD`, SMTP + RDash credentials.
   Payment gateway keys are optional here: install the gateway in the admin under
   **Setup → Plugins** and set its keys under Payment Gateways.
   Using managed Postgres/Redis/S3 instead of the in-stack services? Remove
   those service blocks and set `DATABASE_URL` / `REDIS_ADDR` /
   `RUSTFS_ENDPOINT` accordingly (comments in the compose file).
4. **Domains & TLS**: attach your domain to `frontend` (:3000) and, if the
   payment webhooks need a direct hostname, to `api` (:8080). The platform's
   Traefik terminates TLS and injects labels; the apps honor `X-Forwarded-*`.
5. **Deploy**. Migrations run idempotently on API startup; `/healthz` and
   `/readyz` drive platform health checks; rolling deploys are safe because
   the API is stateless.
6. **Redeploys**: trigger the platform deploy hook/webhook from CI after
   pushing a new image tag.

Notes: whitelist the server's egress IP with RDash before go-live, and set the
production callback URL at your payment gateway to
`{APP_BASE_URL}/api/v1/webhooks/duitku` or `/winpay` (WinPay appends its own
path, such as `/v1.0/qr/qr-mpm-notify`; do not register that part).

## Contributing

Contributions are welcome — start with [`CONTRIBUTING.md`](CONTRIBUTING.md)
(dev setup, the >90% backend coverage gate, the E2E-spec-per-feature rule, and
the Conventional Commits format). Please report security issues privately via
[`SECURITY.md`](SECURITY.md), never in public issues.

## License

WHCMS is released under the [MIT License](LICENSE).

WHMCS® is a trademark of WHMCS Ltd. This project is an independent,
from-scratch implementation and is not affiliated with, endorsed by, or
derived from WHMCS Ltd's products.
