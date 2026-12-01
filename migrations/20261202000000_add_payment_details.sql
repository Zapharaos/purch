-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Payment details
--
-- payment_accounts: the user's own banks and cards (a card optionally belongs to
--   a bank via parent_id). Private to the user.
-- purchase_payments: how a purchase was actually paid — one row per debit. A
--   payment in several instalments (PayPal 4x, Klarna…) is N rows sharing a
--   plan_id, each with its own due date and paid/scheduled status.
-- purchase_reimbursements: money a PERSON (friend, family, colleague) owes the
--   user for this purchase — distinct from merchant refunds (purchase_refunds).
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "payment_accounts"
(
    "id"         uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"    uuid             NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "kind"       varchar(10)      NOT NULL,
    "parent_id"  uuid REFERENCES "payment_accounts" ("id") ON DELETE SET NULL,
    "name"       varchar(80)      NOT NULL,
    "network"    varchar(20)      NOT NULL DEFAULT '', -- visa, mastercard, amex, cb, other
    "card_type"  varchar(10)      NOT NULL DEFAULT '', -- debit, credit, prepaid, virtual
    "last4"      varchar(4)       NOT NULL DEFAULT '',
    "color"      varchar(20)      NOT NULL DEFAULT '',
    "archived"   boolean          NOT NULL DEFAULT false,
    "created_at" timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "payment_accounts_kind_check" CHECK ("kind" IN ('bank', 'card'))
);
CREATE INDEX "idx_payment_accounts_user" ON "payment_accounts" ("user_id");

CREATE TABLE "purchase_payments"
(
    "id"                uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "purchase_id"       uuid             NOT NULL REFERENCES "purchases" ("id") ON DELETE CASCADE,
    "user_id"           uuid             NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "account_id"        uuid REFERENCES "payment_accounts" ("id") ON DELETE SET NULL,
    "method_id"         uuid REFERENCES "shared_references" ("id") ON DELETE SET NULL,
    "amount_cents"      bigint           NOT NULL,
    "due_date"          date             NOT NULL DEFAULT CURRENT_DATE,
    "paid"              boolean          NOT NULL DEFAULT true,
    "plan_id"           uuid,
    "installment_index" integer          NOT NULL DEFAULT 1,
    "installment_count" integer          NOT NULL DEFAULT 1,
    "note"              varchar(200)     NOT NULL DEFAULT '',
    "created_at"        timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_payments_amount_check" CHECK ("amount_cents" > 0)
);
CREATE INDEX "idx_purchase_payments_purchase" ON "purchase_payments" ("purchase_id");
CREATE INDEX "idx_purchase_payments_user_due" ON "purchase_payments" ("user_id", "due_date") WHERE NOT "paid";

CREATE TABLE "purchase_reimbursements"
(
    "id"           uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "purchase_id"  uuid             NOT NULL REFERENCES "purchases" ("id") ON DELETE CASCADE,
    "user_id"      uuid             NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "debtor"       varchar(100)     NOT NULL,
    "amount_cents" bigint           NOT NULL,
    "expected_at"  date,
    "received_at"  date,
    "note"         varchar(200)     NOT NULL DEFAULT '',
    "created_at"   timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_reimbursements_amount_check" CHECK ("amount_cents" > 0)
);
CREATE INDEX "idx_purchase_reimbursements_purchase" ON "purchase_reimbursements" ("purchase_id");
CREATE INDEX "idx_purchase_reimbursements_pending" ON "purchase_reimbursements" ("user_id") WHERE "received_at" IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS "purchase_reimbursements";
DROP TABLE IF EXISTS "purchase_payments";
DROP TABLE IF EXISTS "payment_accounts";
-- +goose StatementEnd
