# Ntchito Plus API

> *Ntchito* means "work" in Chichewa. **Ntchito Plus** is a subscription-based, multi-tenant ERP API that helps businesses run inventory, sales, purchasing, accounting and HR from a single platform.

![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15+-4169E1?logo=postgresql&logoColor=white)
![Status](https://img.shields.io/badge/status-in%20development-orange)

---

## Table of contents

- [Overview](#overview)
- [Modules](#modules)
- [Tech stack](#tech-stack)
- [Architecture](#architecture)
- [Getting started](#getting-started)
- [Configuration](#configuration)
- [Project structure](#project-structure)
- [Authentication](#authentication)
- [Subscriptions and billing](#subscriptions-and-billing)
- [API conventions](#api-conventions)
- [Endpoint overview](#endpoint-overview)
- [Webhooks](#webhooks)
- [Testing](#testing)
- [Deployment](#deployment)
- [Roadmap](#roadmap)
- [Contributing](#contributing)
- [License](#license)

---

## Overview

Ntchito Plus exposes a REST API that powers the Ntchito Plus web and mobile apps, and can also be used directly by customers who want to integrate their own systems.

Key characteristics:

- **Multi-tenant.** Every business is an *organization*. All business data is scoped to an organization and isolated from every other tenant.
- **Subscription-based.** Access to modules and usage limits depends on the organization's active plan. Trials, upgrades, downgrades and cancellations are all supported.
- **Role-based access control.** Users can belong to several organizations with a different role in each.
- **Built for local context.** Defaults to Malawi Kwacha (MWK) and configurable VAT, with support for mobile money payments (Airtel Money, TNM Mpamba) alongside cards and bank transfer.
- **Auditable.** Sensitive changes are written to an append-only audit log, and accounting entries follow double-entry rules.

## Modules

| Module | What it covers |
|---|---|
| **Core** | Organizations, users, roles and permissions, API keys, audit log |
| **Subscriptions** | Plans, subscriptions, billing invoices, payments, entitlements |
| **Inventory** | Products, categories, warehouses, stock levels, stock movements |
| **Contacts** | Customers and suppliers |
| **Sales** | Quotes, sales orders, invoices, customer payments |
| **Purchasing** | Purchase orders and receiving stock |
| **Accounting** | Chart of accounts, journal entries, trial balance, basic reports |
| **HR** | Departments and employees |

Which modules an organization can use depends on its plan.

## Tech stack

- **Language:** Go 1.22+ (uses the enhanced `net/http` `ServeMux` routing)
- **Database:** PostgreSQL 15+ via [`pgx/v5`](https://github.com/jackc/pgx)
- **Migrations:** [`golang-migrate`](https://github.com/golang-migrate/migrate) (or your preferred tool)
- **Auth:** JWT access tokens, rotating refresh tokens, hashed API keys
- **Docs:** OpenAPI 3 spec in `api/openapi.yaml`

## Architecture

```
Client ──HTTPS──▶ Middleware ──▶ Handlers ──▶ Services ──▶ Repositories ──▶ PostgreSQL
                  │
                  ├─ request ID + logging
                  ├─ authentication (JWT / API key)
                  ├─ tenant resolution (X-Organization-ID)
                  ├─ RBAC permission check
                  └─ subscription entitlement check
```

### Multi-tenancy

- Every tenant-owned table has an `organization_id` column.
- The tenant is resolved per request from the authenticated user's membership and the `X-Organization-ID` header.
- Queries always filter by `organization_id`. PostgreSQL **Row-Level Security** is recommended as a second line of defence (see [`SCHEMA.md`](./SCHEMA.md#row-level-security)).

### Entitlement checks

Before a request reaches a module handler, middleware verifies that the organization has a subscription in `trialing` or `active` status whose plan includes that module. Otherwise the API responds with `402 Payment Required` or `403 Forbidden`.

## Getting started

### Prerequisites

- Go 1.22 or later
- PostgreSQL 15 or later
- `make` (optional, for the shortcuts below)

### Setup

```bash
# 1. Clone
git clone https://github.com/raytembo/ntchito_plus.git
cd ntchito_plus

# 2. Create the database
createdb ntchito_plus

# 3. Configure environment
cp .env.example .env
# edit .env and set DATABASE_URL, JWT_SECRET, etc.

# 4. Run migrations
make migrate-up
# or: migrate -path ./migrations -database "$DATABASE_URL" up

# 5. Start the API
make run
# or: go run ./cmd/api
```

The API is now available at `http://localhost:8090/api/v1`.

### Quick check

```bash
curl http://localhost:8090/healthz
# {"status":"ok"}
```

## Configuration

All configuration is through environment variables.

| Variable | Required | Default | Description |
|---|---|---|---|
| `APP_ENV` | no | `development` | `development`, `staging` or `production` |
| `PORT` | no | `8080` | HTTP port |
| `DATABASE_URL` | **yes** | - | PostgreSQL connection string |
| `DB_MAX_CONNS` | no | `10` | Maximum pool connections |
| `JWT_SECRET` | **yes** | - | Secret used to sign access tokens |
| `JWT_ACCESS_TTL` | no | `15m` | Access token lifetime |
| `JWT_REFRESH_TTL` | no | `720h` | Refresh token lifetime |
| `DEFAULT_CURRENCY` | no | `MWK` | Currency for new organizations |
| `DEFAULT_TRIAL_DAYS` | no | `14` | Trial length for new subscriptions |
| `PAYMENT_WEBHOOK_SECRET` | prod | - | Verifies callbacks from payment providers |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASS` | no | - | Outbound email |
| `LOG_LEVEL` | no | `info` | `debug`, `info`, `warn`, `error` |

> Never commit `.env`. Use a secrets manager in production.

## Project structure

A suggested layout. Adjust to match the codebase as it grows.

```
ntchito_plus/
├── cmd/
│   └── api/                # main.go: wiring and server start
├── internal/
│   ├── auth/               # login, tokens, API keys
│   ├── organizations/
│   ├── subscriptions/      # plans, billing, entitlements
│   ├── inventory/
│   ├── contacts/
│   ├── sales/
│   ├── purchasing/
│   ├── accounting/
│   ├── hr/
│   ├── platform/
│   │   ├── database/       # pgx pool, transactions
│   │   ├── httpx/          # respond helpers, middleware
│   │   └── config/
│   └── audit/
├── migrations/             # *.up.sql / *.down.sql
├── api/
│   └── openapi.yaml
├── docs/
├── SCHEMA.md
├── Makefile
└── README.md
```

Each module follows the same shape: `handler.go` (HTTP), `service.go` (business rules), `repository.go` (SQL).

## Authentication

### User sessions (JWT)

```bash
# Log in
curl -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"user@example.com","password":"secret"}'
```

```json
{
  "access_token": "eyJhbGciOi...",
  "refresh_token": "d1f5...",
  "expires_in": 900
}
```

Send the access token and the organization on every request:

```
Authorization: Bearer <access_token>
X-Organization-ID: <organization uuid>
```

When the access token expires, call `POST /auth/refresh` with the refresh token. Refresh tokens are single-use and rotate on every refresh.

### API keys (server-to-server)

Organizations on eligible plans can create API keys with limited scopes:

```
Authorization: Bearer ntp_live_xxxxxxxxxxxxxxxx
```

Keys are shown **once** at creation and stored only as a hash.

## Subscriptions and billing

### Lifecycle

```
          ┌──────────┐  trial ends + payment  ┌────────┐
 signup ─▶│ trialing │───────────────────────▶│ active │◀──┐
          └────┬─────┘                        └───┬────┘   │ payment
               │ trial ends,                      │        │ succeeds
               │ no payment                       ▼        │
               │                            ┌──────────┐   │
               └───────────────────────────▶│ past_due │───┘
                                            └────┬─────┘
                                                 │ grace period ends
                                                 ▼
                                            ┌──────────┐
                                            │ expired  │  (read-only access)
                                            └──────────┘
```

A subscription can also move to `canceled`, either immediately or at the end of the current period.

### Example plans

Plans are data, not code, so they can change without a deploy. The figures below are illustrative.

| | Starter | Business | Enterprise |
|---|---|---|---|
| Users | 3 | 15 | Unlimited |
| Inventory + Sales | ✓ | ✓ | ✓ |
| Purchasing | - | ✓ | ✓ |
| Accounting | - | ✓ | ✓ |
| HR | - | - | ✓ |
| API keys | - | ✓ | ✓ |
| Support | Email | Priority | Dedicated |

Limits and features live in the `plans.limits` and `plans.features` JSON columns (see [`SCHEMA.md`](./SCHEMA.md)).

### Payments

Supported methods: **Airtel Money**, **TNM Mpamba**, card, and bank transfer. Providers confirm payments asynchronously through [webhooks](#webhooks), and a subscription only moves to `active` once a payment is confirmed.

## API conventions

- **Base URL:** `/api/v1`
- **Format:** JSON request and response bodies, UTF-8
- **IDs:** UUIDs
- **Timestamps:** RFC 3339 in UTC, e.g. `2026-12-09T08:30:00Z`
- **Money:** decimal strings with a currency code, e.g. `{"amount": "1500.00", "currency": "MWK"}`

### Pagination

List endpoints accept `limit` (default 25, max 100) and `cursor`:

```
GET /api/v1/products?limit=25&cursor=eyJpZCI6...
```

```json
{
  "data": [ ... ],
  "next_cursor": "eyJpZCI6..."
}
```

### Filtering and sorting

```
GET /api/v1/sales/invoices?status=paid&from=2026-01-01&to=2026-03-31&sort=-issue_date
```

### Errors

All errors share one shape:

```json
{
  "error": {
    "code": "validation_failed",
    "message": "name is required",
    "details": [{ "field": "name", "issue": "required" }]
  }
}
```

| Status | Meaning |
|---|---|
| `400` | Malformed request or validation failure |
| `401` | Missing or invalid credentials |
| `402` | Subscription inactive or expired |
| `403` | Authenticated but not permitted (role or plan) |
| `404` | Resource not found in this organization |
| `409` | Conflict, e.g. duplicate SKU |
| `422` | Business rule violated, e.g. insufficient stock |
| `429` | Rate limit exceeded |
| `500` | Unexpected server error |

### Idempotency

`POST` requests that create money-related records (payments, invoices) accept an `Idempotency-Key` header. Repeating a request with the same key returns the original result instead of creating a duplicate.

## Endpoint overview

Full details are in `api/openapi.yaml`.

### Auth and organizations

| Method | Path | Description |
|---|---|---|
| `POST` | `/auth/register` | Create a user and a new organization |
| `POST` | `/auth/login` | Log in |
| `POST` | `/auth/refresh` | Rotate tokens |
| `POST` | `/auth/logout` | Revoke the refresh token |
| `GET` | `/organizations/{id}` | Get organization |
| `PUT` | `/organizations/{id}` | Update organization |
| `GET` / `POST` | `/organizations/{id}/members` | List or invite members |
| `GET` / `POST` / `DELETE` | `/api-keys` | Manage API keys |

### Subscriptions

| Method | Path | Description |
|---|---|---|
| `GET` | `/plans` | List available plans (public) |
| `GET` | `/subscription` | Current subscription and entitlements |
| `POST` | `/subscription` | Subscribe or change plan |
| `POST` | `/subscription/cancel` | Cancel (immediately or at period end) |
| `GET` | `/billing/invoices` | Billing invoices |
| `POST` | `/billing/payments` | Initiate a payment |

### Inventory

| Method | Path | Description |
|---|---|---|
| `GET` / `POST` | `/products` | List or create products |
| `GET` / `PUT` / `DELETE` | `/products/{id}` | Read, update or archive a product |
| `GET` / `POST` | `/warehouses` | Manage warehouses |
| `GET` | `/stock` | Current stock levels |
| `POST` | `/stock/adjustments` | Manual stock adjustment |
| `POST` | `/stock/transfers` | Transfer between warehouses |

### Contacts

| Method | Path | Description |
|---|---|---|
| `GET` / `POST` | `/customers` | List or create customers |
| `GET` / `PUT` / `DELETE` | `/customers/{id}` | Manage a customer |
| `GET` / `POST` | `/suppliers` | List or create suppliers |
| `GET` / `PUT` / `DELETE` | `/suppliers/{id}` | Manage a supplier |

### Sales

| Method | Path | Description |
|---|---|---|
| `GET` / `POST` | `/sales/orders` | List or create sales orders |
| `POST` | `/sales/orders/{id}/confirm` | Confirm an order (reserves stock) |
| `POST` | `/sales/orders/{id}/invoice` | Generate an invoice from an order |
| `GET` / `POST` | `/sales/invoices` | List or create invoices |
| `POST` | `/sales/invoices/{id}/payments` | Record a payment |

### Purchasing

| Method | Path | Description |
|---|---|---|
| `GET` / `POST` | `/purchasing/orders` | List or create purchase orders |
| `POST` | `/purchasing/orders/{id}/receive` | Receive goods into a warehouse |

### Accounting

| Method | Path | Description |
|---|---|---|
| `GET` / `POST` | `/accounting/accounts` | Chart of accounts |
| `GET` / `POST` | `/accounting/journal-entries` | Journal entries |
| `GET` | `/accounting/reports/trial-balance` | Trial balance |
| `GET` | `/accounting/reports/profit-and-loss` | Profit and loss |

### HR

| Method | Path | Description |
|---|---|---|
| `GET` / `POST` | `/hr/departments` | Departments |
| `GET` / `POST` | `/hr/employees` | Employees |
| `GET` / `PUT` | `/hr/employees/{id}` | Read or update an employee |

### Example: create a product

```bash
curl -X POST http://localhost:8080/api/v1/products \
  -H "Authorization: Bearer $TOKEN" \
  -H "X-Organization-ID: $ORG_ID" \
  -H "Content-Type: application/json" \
  -d '{
    "sku": "MAIZE-50KG",
    "name": "Maize flour 50kg",
    "unit": "bag",
    "cost_price": "38000.00",
    "sale_price": "45000.00",
    "track_stock": true,
    "reorder_level": 20
  }'
```

## Webhooks

### Incoming (from payment providers)

| Path | Purpose |
|---|---|
| `POST /webhooks/payments/{provider}` | Payment confirmation callbacks |

Requests are verified using `PAYMENT_WEBHOOK_SECRET` (or the provider's signature scheme) before any state changes. Handlers must be idempotent, since providers may retry.

### Outgoing (to customers)

Organizations on eligible plans can register endpoints to receive events such as:

- `invoice.created`, `invoice.paid`
- `stock.low`
- `subscription.renewed`, `subscription.past_due`, `subscription.canceled`

Payloads are signed with an HMAC header so receivers can verify authenticity.

## Testing

```bash
# Unit tests
go test ./...

# With race detector and coverage
go test -race -cover ./...

# Integration tests (needs a test database)
TEST_DATABASE_URL=postgres://localhost/ntchito_plus_test go test -tags=integration ./...
```

Integration tests should run each test inside a transaction that is rolled back, so tests stay isolated and fast.

## Deployment

- Build a static binary: `CGO_ENABLED=0 go build -o bin/api ./cmd/api`
- Run migrations as a separate step before starting a new version.
- Put the API behind a TLS-terminating reverse proxy.
- Expose `/healthz` (liveness) and `/readyz` (checks the database) for orchestration.
- Run scheduled jobs (subscription renewals, trial expiry, overdue reminders) as a separate worker process or cron task.
- Back up PostgreSQL regularly and test restores.

## Roadmap

- [ ] Core: auth, organizations, roles
- [ ] Subscriptions and mobile money payments
- [ ] Inventory and contacts
- [ ] Sales and purchasing
- [ ] Accounting and reports
- [ ] HR and payroll
- [ ] Outgoing webhooks
- [ ] Multi-currency support
- [ ] Offline-friendly sync for mobile
- [ ] Public OpenAPI docs site

## Contributing

1. Create a feature branch from `main`.
2. Keep changes focused and add tests.
3. Run `gofmt`, `go vet ./...` and `go test ./...` before opening a pull request.
4. Add a migration (up and down) for any schema change and update [`SCHEMA.md`](./SCHEMA.md).

## License

Proprietary. All rights reserved. Replace this section if you choose a different license.
