# Ntchito Plus Database Schema

PostgreSQL 15+ schema for the Ntchito Plus ERP API. This document is the reference for the data model. The SQL is meant to be split into migrations under `migrations/`.

## Contents

- [Conventions](#conventions)
- [Entity overview](#entity-overview)
- [Setup](#setup)
- [Core](#core)
- [Subscriptions](#subscriptions)
- [Contacts](#contacts)
- [Inventory](#inventory)
- [Sales](#sales)
- [Purchasing](#purchasing)
- [Accounting](#accounting)
- [HR](#hr)
- [Document numbering](#document-numbering)
- [Row-Level Security](#row-level-security)
- [Design notes](#design-notes)

---

## Conventions

| Topic | Rule |
|---|---|
| **Primary keys** | `UUID` with `gen_random_uuid()`. Avoids guessable IDs in a public API. |
| **Tenancy** | Every tenant-owned table has `organization_id UUID NOT NULL REFERENCES organizations(id)`. |
| **Money** | `NUMERIC(14,2)`, never `FLOAT`. A `currency` column (ISO 4217, e.g. `MWK`) sits beside amounts. |
| **Quantities** | `NUMERIC(14,3)` to allow fractional units (kg, litres). |
| **Timestamps** | `TIMESTAMPTZ`, stored in UTC. `created_at` and `updated_at` on most tables. |
| **Soft delete** | `deleted_at TIMESTAMPTZ` on master data (products, customers, ...). Transactional records are voided, not deleted. |
| **Statuses** | `TEXT` with a `CHECK` constraint, which is easier to migrate than native enums. |
| **Naming** | `snake_case`, plural table names, `<table_singular>_id` for foreign keys. |
| **Uniqueness** | Business keys are unique *per organization*, e.g. `UNIQUE (organization_id, sku)`. |

## Entity overview

```mermaid
erDiagram
    organizations ||--o{ memberships : has
    users ||--o{ memberships : joins
    roles ||--o{ memberships : assigned
    roles ||--o{ role_permissions : grants
    permissions ||--o{ role_permissions : in
    organizations ||--o{ api_keys : owns
    organizations ||--o{ subscriptions : has
    plans ||--o{ subscriptions : defines
    subscriptions ||--o{ billing_invoices : bills
    billing_invoices ||--o{ billing_payments : paid_by

    organizations ||--o{ customers : has
    organizations ||--o{ suppliers : has
    organizations ||--o{ products : has
    product_categories ||--o{ products : groups
    products ||--o{ stock_levels : stocked_as
    warehouses ||--o{ stock_levels : holds
    products ||--o{ stock_movements : moves

    customers ||--o{ sales_orders : places
    sales_orders ||--o{ sales_order_items : contains
    sales_orders ||--o{ sales_invoices : billed_as
    sales_invoices ||--o{ sales_invoice_items : contains
    sales_invoices ||--o{ sales_payments : settled_by

    suppliers ||--o{ purchase_orders : receives
    purchase_orders ||--o{ purchase_order_items : contains

    accounts ||--o{ journal_lines : posted_to
    journal_entries ||--o{ journal_lines : contains

    departments ||--o{ employees : employs
```

## Setup

```sql
CREATE EXTENSION IF NOT EXISTS citext;    -- case-insensitive emails

-- Keeps updated_at current. Attach with a trigger per table (see end of file).
CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
```

---

## Core

Organizations, users, access control and auditing.

```sql
CREATE TABLE organizations (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT        NOT NULL,
    slug          TEXT        NOT NULL UNIQUE,
    country       CHAR(2)     NOT NULL DEFAULT 'MW',
    base_currency CHAR(3)     NOT NULL DEFAULT 'MWK',
    tax_number    TEXT,
    phone         TEXT,
    email         CITEXT,
    address       TEXT,
    status        TEXT        NOT NULL DEFAULT 'active'
                  CHECK (status IN ('active', 'suspended', 'closed')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);

CREATE TABLE users (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email             CITEXT      NOT NULL UNIQUE,
    password_hash     TEXT        NOT NULL,
    full_name         TEXT        NOT NULL,
    phone             TEXT,
    is_active         BOOLEAN     NOT NULL DEFAULT TRUE,
    email_verified_at TIMESTAMPTZ,
    last_login_at     TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Roles: organization_id IS NULL means a built-in system role (owner, admin, ...).
CREATE TABLE roles (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
    name            TEXT    NOT NULL,
    description     TEXT,
    is_system       BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (organization_id, name)
);

CREATE TABLE permissions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code        TEXT NOT NULL UNIQUE,   -- e.g. 'inventory.products.write'
    description TEXT
);

CREATE TABLE role_permissions (
    role_id       UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id UUID NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

-- A user can belong to many organizations with a different role in each.
CREATE TABLE memberships (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id         UUID NOT NULL REFERENCES roles(id),
    status          TEXT NOT NULL DEFAULT 'active'
                    CHECK (status IN ('invited', 'active', 'disabled')),
    invited_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (organization_id, user_id)
);

CREATE TABLE refresh_tokens (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE api_keys (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name            TEXT   NOT NULL,
    key_prefix      TEXT   NOT NULL,          -- first characters, shown in the UI
    key_hash        TEXT   NOT NULL UNIQUE,   -- the full key is never stored
    scopes          TEXT[] NOT NULL DEFAULT '{}',
    last_used_at    TIMESTAMPTZ,
    expires_at      TIMESTAMPTZ,
    revoked_at      TIMESTAMPTZ,
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Append-only. Never UPDATE or DELETE rows here.
CREATE TABLE audit_logs (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id UUID REFERENCES organizations(id),
    user_id         UUID REFERENCES users(id),
    action          TEXT NOT NULL,            -- 'create', 'update', 'delete', 'login', ...
    entity_type     TEXT NOT NULL,            -- 'product', 'sales_invoice', ...
    entity_id       UUID,
    changes         JSONB,                    -- before/after or relevant fields
    ip_address      INET,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_memberships_user      ON memberships (user_id);
CREATE INDEX idx_refresh_tokens_user   ON refresh_tokens (user_id);
CREATE INDEX idx_api_keys_org          ON api_keys (organization_id);
CREATE INDEX idx_audit_org_created     ON audit_logs (organization_id, created_at DESC);
CREATE INDEX idx_audit_entity          ON audit_logs (entity_type, entity_id);
```

---

## Subscriptions

Plans are global (not tenant-owned). Each organization has at most one live subscription.

```sql
CREATE TABLE plans (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code             TEXT          NOT NULL UNIQUE,      -- 'starter', 'business', ...
    name             TEXT          NOT NULL,
    description      TEXT,
    price_amount     NUMERIC(14,2) NOT NULL CHECK (price_amount >= 0),
    currency         CHAR(3)       NOT NULL DEFAULT 'MWK',
    billing_interval TEXT          NOT NULL CHECK (billing_interval IN ('month', 'year')),
    trial_days       INT           NOT NULL DEFAULT 0,
    -- e.g. {"max_users": 15, "max_products": 5000}
    limits           JSONB         NOT NULL DEFAULT '{}',
    -- e.g. ["inventory", "sales", "purchasing", "accounting"]
    features         JSONB         NOT NULL DEFAULT '[]',
    is_active        BOOLEAN       NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ   NOT NULL DEFAULT now()
);

CREATE TABLE subscriptions (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id      UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    plan_id              UUID NOT NULL REFERENCES plans(id),
    status               TEXT NOT NULL
                         CHECK (status IN ('trialing', 'active', 'past_due', 'canceled', 'expired')),
    trial_ends_at        TIMESTAMPTZ,
    current_period_start TIMESTAMPTZ NOT NULL,
    current_period_end   TIMESTAMPTZ NOT NULL,
    cancel_at_period_end BOOLEAN     NOT NULL DEFAULT FALSE,
    canceled_at          TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Only one live subscription per organization.
CREATE UNIQUE INDEX uq_subscriptions_live
    ON subscriptions (organization_id)
    WHERE status IN ('trialing', 'active', 'past_due');

CREATE TABLE billing_invoices (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID          NOT NULL REFERENCES organizations(id),
    subscription_id UUID          NOT NULL REFERENCES subscriptions(id),
    number          TEXT          NOT NULL UNIQUE,
    amount          NUMERIC(14,2) NOT NULL CHECK (amount >= 0),
    currency        CHAR(3)       NOT NULL,
    status          TEXT          NOT NULL DEFAULT 'open'
                    CHECK (status IN ('draft', 'open', 'paid', 'void', 'uncollectible')),
    period_start    TIMESTAMPTZ   NOT NULL,
    period_end      TIMESTAMPTZ   NOT NULL,
    due_at          TIMESTAMPTZ   NOT NULL,
    paid_at         TIMESTAMPTZ,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now()
);

CREATE TABLE billing_payments (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id    UUID          NOT NULL REFERENCES organizations(id),
    billing_invoice_id UUID          NOT NULL REFERENCES billing_invoices(id),
    provider           TEXT          NOT NULL
                       CHECK (provider IN ('airtel_money', 'tnm_mpamba', 'card', 'bank_transfer')),
    provider_reference TEXT,                       -- transaction ID from the provider
    amount             NUMERIC(14,2) NOT NULL CHECK (amount > 0),
    currency           CHAR(3)       NOT NULL,
    status             TEXT          NOT NULL DEFAULT 'pending'
                       CHECK (status IN ('pending', 'succeeded', 'failed', 'refunded')),
    idempotency_key    TEXT UNIQUE,
    raw_payload        JSONB,                      -- provider callback, for support and audits
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ   NOT NULL DEFAULT now()
);

-- A provider reference should only ever be recorded once.
CREATE UNIQUE INDEX uq_billing_payments_provider_ref
    ON billing_payments (provider, provider_reference)
    WHERE provider_reference IS NOT NULL;

CREATE INDEX idx_subscriptions_org      ON subscriptions (organization_id);
CREATE INDEX idx_subscriptions_period   ON subscriptions (current_period_end) WHERE status IN ('trialing', 'active');
CREATE INDEX idx_billing_invoices_org   ON billing_invoices (organization_id, created_at DESC);
CREATE INDEX idx_billing_payments_inv   ON billing_payments (billing_invoice_id);
```

---

## Contacts

```sql
CREATE TABLE customers (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    code            TEXT,
    name            TEXT NOT NULL,
    email           CITEXT,
    phone           TEXT,
    address         TEXT,
    tax_number      TEXT,
    credit_limit    NUMERIC(14,2) NOT NULL DEFAULT 0,
    is_active       BOOLEAN       NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    UNIQUE (organization_id, code)
);

CREATE TABLE suppliers (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    code            TEXT,
    name            TEXT NOT NULL,
    email           CITEXT,
    phone           TEXT,
    address         TEXT,
    tax_number      TEXT,
    is_active       BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    UNIQUE (organization_id, code)
);

CREATE INDEX idx_customers_org_name ON customers (organization_id, name);
CREATE INDEX idx_suppliers_org_name ON suppliers (organization_id, name);
```

---

## Inventory

```sql
CREATE TABLE tax_rates (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name            TEXT         NOT NULL,                 -- 'VAT', 'Zero-rated', ...
    rate            NUMERIC(5,2) NOT NULL CHECK (rate >= 0 AND rate <= 100),
    is_default      BOOLEAN      NOT NULL DEFAULT FALSE,
    UNIQUE (organization_id, name)
);

CREATE TABLE product_categories (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    parent_id       UUID REFERENCES product_categories(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    UNIQUE (organization_id, parent_id, name)
);

CREATE TABLE products (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    category_id     UUID REFERENCES product_categories(id) ON DELETE SET NULL,
    tax_rate_id     UUID REFERENCES tax_rates(id),
    sku             TEXT          NOT NULL,
    name            TEXT          NOT NULL,
    description     TEXT,
    unit            TEXT          NOT NULL DEFAULT 'each',   -- 'each', 'kg', 'bag', ...
    cost_price      NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (cost_price >= 0),
    sale_price      NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (sale_price >= 0),
    track_stock     BOOLEAN       NOT NULL DEFAULT TRUE,
    reorder_level   NUMERIC(14,3) NOT NULL DEFAULT 0,
    is_active       BOOLEAN       NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    UNIQUE (organization_id, sku)
);

CREATE TABLE warehouses (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    code            TEXT    NOT NULL,
    name            TEXT    NOT NULL,
    address         TEXT,
    is_default      BOOLEAN NOT NULL DEFAULT FALSE,
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    UNIQUE (organization_id, code)
);

-- Current quantity per product per warehouse. Maintained alongside stock_movements.
CREATE TABLE stock_levels (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    product_id      UUID NOT NULL REFERENCES products(id)   ON DELETE CASCADE,
    warehouse_id    UUID NOT NULL REFERENCES warehouses(id) ON DELETE CASCADE,
    quantity        NUMERIC(14,3) NOT NULL DEFAULT 0,
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    PRIMARY KEY (product_id, warehouse_id)
);

-- Immutable ledger of every stock change. quantity is signed: + in, - out.
CREATE TABLE stock_movements (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    product_id      UUID NOT NULL REFERENCES products(id),
    warehouse_id    UUID NOT NULL REFERENCES warehouses(id),
    movement_type   TEXT NOT NULL
                    CHECK (movement_type IN ('purchase', 'sale', 'adjustment',
                                             'transfer_in', 'transfer_out', 'return')),
    quantity        NUMERIC(14,3) NOT NULL CHECK (quantity <> 0),
    unit_cost       NUMERIC(14,2),
    reference_type  TEXT,                  -- 'sales_invoice', 'purchase_order', ...
    reference_id    UUID,
    note            TEXT,
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_products_org_name     ON products (organization_id, name);
CREATE INDEX idx_products_category     ON products (category_id);
CREATE INDEX idx_stock_levels_org      ON stock_levels (organization_id);
CREATE INDEX idx_stock_mov_product     ON stock_movements (product_id, created_at DESC);
CREATE INDEX idx_stock_mov_reference   ON stock_movements (reference_type, reference_id);
```

---

## Sales

```sql
CREATE TABLE sales_orders (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    customer_id     UUID NOT NULL REFERENCES customers(id),
    warehouse_id    UUID REFERENCES warehouses(id),
    number          TEXT          NOT NULL,
    status          TEXT          NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'confirmed', 'fulfilled', 'invoiced', 'canceled')),
    order_date      DATE          NOT NULL DEFAULT CURRENT_DATE,
    currency        CHAR(3)       NOT NULL,
    subtotal        NUMERIC(14,2) NOT NULL DEFAULT 0,
    tax_total       NUMERIC(14,2) NOT NULL DEFAULT 0,
    total           NUMERIC(14,2) NOT NULL DEFAULT 0,
    notes           TEXT,
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    UNIQUE (organization_id, number)
);

CREATE TABLE sales_order_items (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    sales_order_id  UUID NOT NULL REFERENCES sales_orders(id) ON DELETE CASCADE,
    product_id      UUID NOT NULL REFERENCES products(id),
    description     TEXT,
    quantity        NUMERIC(14,3) NOT NULL CHECK (quantity > 0),
    unit_price      NUMERIC(14,2) NOT NULL CHECK (unit_price >= 0),
    discount_pct    NUMERIC(5,2)  NOT NULL DEFAULT 0 CHECK (discount_pct BETWEEN 0 AND 100),
    tax_rate        NUMERIC(5,2)  NOT NULL DEFAULT 0,   -- copied at time of sale
    line_total      NUMERIC(14,2) NOT NULL
);

CREATE TABLE sales_invoices (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    customer_id     UUID NOT NULL REFERENCES customers(id),
    sales_order_id  UUID REFERENCES sales_orders(id),
    number          TEXT          NOT NULL,
    status          TEXT          NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'sent', 'partially_paid', 'paid', 'void')),
    issue_date      DATE          NOT NULL DEFAULT CURRENT_DATE,
    due_date        DATE          NOT NULL,
    currency        CHAR(3)       NOT NULL,
    subtotal        NUMERIC(14,2) NOT NULL DEFAULT 0,
    tax_total       NUMERIC(14,2) NOT NULL DEFAULT 0,
    total           NUMERIC(14,2) NOT NULL DEFAULT 0,
    amount_paid     NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (amount_paid >= 0),
    notes           TEXT,
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    UNIQUE (organization_id, number),
    CHECK (amount_paid <= total)
);

CREATE TABLE sales_invoice_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    sales_invoice_id UUID NOT NULL REFERENCES sales_invoices(id) ON DELETE CASCADE,
    product_id       UUID REFERENCES products(id),
    description      TEXT          NOT NULL,
    quantity         NUMERIC(14,3) NOT NULL CHECK (quantity > 0),
    unit_price       NUMERIC(14,2) NOT NULL CHECK (unit_price >= 0),
    discount_pct     NUMERIC(5,2)  NOT NULL DEFAULT 0,
    tax_rate         NUMERIC(5,2)  NOT NULL DEFAULT 0,
    line_total       NUMERIC(14,2) NOT NULL
);

CREATE TABLE sales_payments (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    sales_invoice_id UUID NOT NULL REFERENCES sales_invoices(id),
    method           TEXT          NOT NULL
                     CHECK (method IN ('cash', 'airtel_money', 'tnm_mpamba', 'card', 'bank_transfer', 'cheque')),
    amount           NUMERIC(14,2) NOT NULL CHECK (amount > 0),
    paid_at          TIMESTAMPTZ   NOT NULL DEFAULT now(),
    reference        TEXT,
    idempotency_key  TEXT UNIQUE,
    created_by       UUID REFERENCES users(id),
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT now()
);

CREATE INDEX idx_sales_orders_org_date     ON sales_orders (organization_id, order_date DESC);
CREATE INDEX idx_sales_orders_customer     ON sales_orders (customer_id);
CREATE INDEX idx_sales_order_items_order   ON sales_order_items (sales_order_id);
CREATE INDEX idx_sales_invoices_org_status ON sales_invoices (organization_id, status);
CREATE INDEX idx_sales_invoices_customer   ON sales_invoices (customer_id);
CREATE INDEX idx_sales_invoices_due        ON sales_invoices (due_date) WHERE status IN ('sent', 'partially_paid');
CREATE INDEX idx_sales_invoice_items_inv   ON sales_invoice_items (sales_invoice_id);
CREATE INDEX idx_sales_payments_invoice    ON sales_payments (sales_invoice_id);
```

---

## Purchasing

```sql
CREATE TABLE purchase_orders (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    supplier_id     UUID NOT NULL REFERENCES suppliers(id),
    warehouse_id    UUID REFERENCES warehouses(id),     -- default receiving warehouse
    number          TEXT          NOT NULL,
    status          TEXT          NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'sent', 'partially_received', 'received', 'canceled')),
    order_date      DATE          NOT NULL DEFAULT CURRENT_DATE,
    expected_date   DATE,
    currency        CHAR(3)       NOT NULL,
    subtotal        NUMERIC(14,2) NOT NULL DEFAULT 0,
    tax_total       NUMERIC(14,2) NOT NULL DEFAULT 0,
    total           NUMERIC(14,2) NOT NULL DEFAULT 0,
    notes           TEXT,
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    UNIQUE (organization_id, number)
);

CREATE TABLE purchase_order_items (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    purchase_order_id UUID NOT NULL REFERENCES purchase_orders(id) ON DELETE CASCADE,
    product_id        UUID NOT NULL REFERENCES products(id),
    quantity          NUMERIC(14,3) NOT NULL CHECK (quantity > 0),
    quantity_received NUMERIC(14,3) NOT NULL DEFAULT 0 CHECK (quantity_received >= 0),
    unit_cost         NUMERIC(14,2) NOT NULL CHECK (unit_cost >= 0),
    tax_rate          NUMERIC(5,2)  NOT NULL DEFAULT 0,
    line_total        NUMERIC(14,2) NOT NULL
);

CREATE INDEX idx_purchase_orders_org_date ON purchase_orders (organization_id, order_date DESC);
CREATE INDEX idx_purchase_orders_supplier ON purchase_orders (supplier_id);
CREATE INDEX idx_po_items_order           ON purchase_order_items (purchase_order_id);
```

> Supplier bills and supplier payments are planned as a follow-up, mirroring `sales_invoices` and `sales_payments`.

---

## Accounting

Double-entry bookkeeping: every journal entry must have total debits equal to total credits.

```sql
CREATE TABLE accounts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    parent_id       UUID REFERENCES accounts(id) ON DELETE SET NULL,
    code            TEXT NOT NULL,                      -- '1000', '4000', ...
    name            TEXT NOT NULL,
    type            TEXT NOT NULL
                    CHECK (type IN ('asset', 'liability', 'equity', 'revenue', 'expense')),
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    UNIQUE (organization_id, code)
);

CREATE TABLE journal_entries (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    entry_date      DATE        NOT NULL,
    memo            TEXT,
    source_type     TEXT,                  -- 'sales_invoice', 'sales_payment', 'manual', ...
    source_id       UUID,
    posted_at       TIMESTAMPTZ,           -- NULL = draft; posted entries are immutable
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE journal_lines (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    journal_entry_id UUID NOT NULL REFERENCES journal_entries(id) ON DELETE CASCADE,
    account_id       UUID NOT NULL REFERENCES accounts(id),
    debit            NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (debit  >= 0),
    credit           NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (credit >= 0),
    description      TEXT,
    -- a line is either a debit or a credit, never both and never empty
    CHECK ((debit = 0) <> (credit = 0))
);

CREATE INDEX idx_accounts_org            ON accounts (organization_id);
CREATE INDEX idx_journal_entries_org_date ON journal_entries (organization_id, entry_date DESC);
CREATE INDEX idx_journal_entries_source   ON journal_entries (source_type, source_id);
CREATE INDEX idx_journal_lines_entry      ON journal_lines (journal_entry_id);
CREATE INDEX idx_journal_lines_account    ON journal_lines (account_id);
```

Balance enforcement (debits = credits) is done when an entry is posted. Do this inside the posting transaction in application code, or with a deferred constraint trigger:

```sql
CREATE OR REPLACE FUNCTION check_journal_balanced() RETURNS trigger AS $$
DECLARE
    diff NUMERIC;
BEGIN
    SELECT COALESCE(SUM(debit - credit), 0) INTO diff
    FROM journal_lines
    WHERE journal_entry_id = COALESCE(NEW.journal_entry_id, OLD.journal_entry_id);

    IF diff <> 0 THEN
        RAISE EXCEPTION 'journal entry % is not balanced (difference %)',
            COALESCE(NEW.journal_entry_id, OLD.journal_entry_id), diff;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER trg_journal_balanced
    AFTER INSERT OR UPDATE OR DELETE ON journal_lines
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_journal_balanced();
```

---

## HR

```sql
CREATE TABLE departments (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    UNIQUE (organization_id, name)
);

CREATE TABLE employees (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         UUID REFERENCES users(id) ON DELETE SET NULL,   -- if they can log in
    department_id   UUID REFERENCES departments(id) ON DELETE SET NULL,
    employee_number TEXT        NOT NULL,
    first_name      TEXT        NOT NULL,
    last_name       TEXT        NOT NULL,
    email           CITEXT,
    phone           TEXT,
    national_id     TEXT,
    job_title       TEXT,
    employment_type TEXT        NOT NULL DEFAULT 'full_time'
                    CHECK (employment_type IN ('full_time', 'part_time', 'contract', 'intern')),
    hire_date       DATE        NOT NULL,
    termination_date DATE,
    salary_amount   NUMERIC(14,2),
    salary_currency CHAR(3),
    status          TEXT        NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'on_leave', 'terminated')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    UNIQUE (organization_id, employee_number)
);

CREATE INDEX idx_employees_org_name ON employees (organization_id, last_name, first_name);
CREATE INDEX idx_employees_dept     ON employees (department_id);
```

---

## Document numbering

Human-friendly numbers (`INV-2026-0001`) are generated per organization and document type. Increment inside the same transaction that creates the document, using a row lock so two requests never get the same number.

```sql
CREATE TABLE document_sequences (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    doc_type        TEXT NOT NULL,          -- 'sales_order', 'sales_invoice', 'purchase_order'
    prefix          TEXT NOT NULL,          -- 'INV-'
    next_number     BIGINT NOT NULL DEFAULT 1,
    PRIMARY KEY (organization_id, doc_type)
);
```

```sql
-- Inside the transaction that creates the invoice:
UPDATE document_sequences
SET    next_number = next_number + 1
WHERE  organization_id = $1 AND doc_type = 'sales_invoice'
RETURNING prefix || lpad((next_number - 1)::text, 5, '0');
```

---

## Row-Level Security

Application queries should always filter by `organization_id`. RLS adds a database-level safety net so a missed `WHERE` clause cannot leak another tenant's data.

```sql
-- Example for one table. Repeat for every tenant-owned table.
ALTER TABLE products ENABLE ROW LEVEL SECURITY;
ALTER TABLE products FORCE  ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON products
    USING (organization_id = current_setting('app.current_org', true)::uuid)
    WITH CHECK (organization_id = current_setting('app.current_org', true)::uuid);
```

Set the tenant at the start of each request's transaction in Go:

```go
tx, _ := pool.Begin(ctx)
defer tx.Rollback(ctx)

// set_config(..., true) scopes the setting to this transaction only
_, err := tx.Exec(ctx, "SELECT set_config('app.current_org', $1, true)", orgID)
```

Notes:

- The application must connect as a role that is **not** a superuser and does **not** own the tables (or use `FORCE ROW LEVEL SECURITY`), otherwise policies are bypassed.
- Tables without an `organization_id` of their own (e.g. `sales_order_items`) are protected through their parent, or get a policy using a `EXISTS` subquery on the parent.
- `plans` and `permissions` are global and do not use RLS.

---

## Design notes

**Stock is a ledger plus a cache.** `stock_movements` is the source of truth and never changes. `stock_levels` is the fast lookup, updated in the same transaction as each movement. If they ever drift, `stock_levels` can be rebuilt from the ledger.

**Prices and tax rates are copied onto line items.** Changing a product's price or the VAT rate later must not rewrite historical invoices.

**Posted accounting entries are immutable.** To correct a mistake, post a reversing entry rather than editing or deleting.

**Invoices are voided, not deleted.** This keeps document numbers gap-free and the audit trail intact.

**Entitlements come from the plan.** Application code reads `plans.limits` and `plans.features` for the organization's live subscription. For example, before creating a user it checks the current member count against `limits->>'max_users'`.

**Payments are idempotent.** `idempotency_key` and the unique `(provider, provider_reference)` index protect against duplicate charges when a client or a payment provider retries.

### Attaching `updated_at` triggers

```sql
-- Repeat for each table that has an updated_at column.
CREATE TRIGGER trg_products_updated_at
    BEFORE UPDATE ON products
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
```

Or generate them all at once:

```sql
DO $$
DECLARE t TEXT;
BEGIN
    FOR t IN
        SELECT table_name FROM information_schema.columns
        WHERE table_schema = 'public' AND column_name = 'updated_at'
    LOOP
        EXECUTE format(
            'CREATE TRIGGER trg_%I_updated_at BEFORE UPDATE ON %I
             FOR EACH ROW EXECUTE FUNCTION set_updated_at()', t, t);
    END LOOP;
END $$;
```

### Suggested migration order

1. Extensions and `set_updated_at`
2. Core (`organizations`, `users`, `roles`, `permissions`, `role_permissions`, `memberships`, `refresh_tokens`, `api_keys`, `audit_logs`)
3. Subscriptions
4. Contacts, then Inventory
5. Sales and Purchasing
6. Accounting, then HR
7. `document_sequences`, RLS policies, `updated_at` triggers
