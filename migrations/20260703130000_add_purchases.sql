-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Purchase references (brands, platforms, brokers, categories, tags)
--
-- A single user-scoped table backs every kind of reusable reference. The `kind`
-- column discriminates between them. Categories and tags use `color`; the other
-- kinds simply leave it empty.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_references"
(
    "id"         uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"    uuid             NOT NULL,
    "kind"       varchar(16)      NOT NULL,
    "name"       varchar(120)     NOT NULL,
    "color"      varchar(9)       NOT NULL DEFAULT '',
    "updated_at" timestamptz      NOT NULL,
    "created_at" timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_references_kind_check"
        CHECK ("kind" IN ('brand', 'platform', 'broker', 'category', 'tag'))
);

ALTER TABLE "purchase_references"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;

-- Case-insensitive uniqueness per user and kind (no duplicate "Amazon"/"amazon").
CREATE UNIQUE INDEX "idx_purchase_references_unique"
    ON "purchase_references" ("user_id", "kind", lower("name"));

CREATE INDEX "idx_purchase_references_user_kind"
    ON "purchase_references" ("user_id", "kind");

-- ─────────────────────────────────────────────────────────────────────────────
-- Purchases
--
-- All monetary amounts are stored as integer cents (bigint) to avoid floating
-- point rounding errors. Derived values (final cost, margin, cashback rate…) are
-- computed at read time, never stored.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchases"
(
    "id"                 uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"            uuid             NOT NULL,
    "label"              varchar(200)     NOT NULL DEFAULT '',
    "brand_id"           uuid,
    "platform_id"        uuid,
    "broker_id"          uuid,
    "currency"           varchar(3)       NOT NULL DEFAULT 'EUR',
    "price_cents"        bigint           NOT NULL DEFAULT 0,
    "retail_price_cents" bigint           NOT NULL DEFAULT 0,
    "cashback_cents"     bigint           NOT NULL DEFAULT 0,
    "refunded_cents"     bigint           NOT NULL DEFAULT 0,
    "status"             varchar(24)      NOT NULL DEFAULT 'ordered',
    "purchased_at"       date             NOT NULL,
    "expected_refund_at" date,
    "refunded_at"        timestamptz,
    "order_number"       varchar(120)     NOT NULL DEFAULT '',
    "link"               text             NOT NULL DEFAULT '',
    "payment_method"     varchar(60)      NOT NULL DEFAULT '',
    "note"               text             NOT NULL DEFAULT '',
    "updated_at"         timestamptz      NOT NULL,
    "created_at"         timestamptz      NOT NULL DEFAULT (NOW()),
    "deleted_at"         timestamptz,
    CONSTRAINT "purchases_status_check"
        CHECK ("status" IN ('ordered', 'paid', 'received', 'cashback_requested',
                            'refunded', 'closed', 'cancelled', 'disputed'))
);

ALTER TABLE "purchases"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("brand_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("platform_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("broker_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_purchases_user_id" ON "purchases" ("user_id");
CREATE INDEX "idx_purchases_user_purchased_at" ON "purchases" ("user_id", "purchased_at");
CREATE INDEX "idx_purchases_user_status" ON "purchases" ("user_id", "status");

-- ─────────────────────────────────────────────────────────────────────────────
-- Purchase ↔ category / tag links (many-to-many)
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_category_links"
(
    "purchase_id"  uuid NOT NULL,
    "reference_id" uuid NOT NULL,
    PRIMARY KEY ("purchase_id", "reference_id")
);

ALTER TABLE "purchase_category_links"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_category_links"
    ADD FOREIGN KEY ("reference_id") REFERENCES "purchase_references" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_purchase_category_links_reference" ON "purchase_category_links" ("reference_id");

CREATE TABLE "purchase_tag_links"
(
    "purchase_id"  uuid NOT NULL,
    "reference_id" uuid NOT NULL,
    PRIMARY KEY ("purchase_id", "reference_id")
);

ALTER TABLE "purchase_tag_links"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_tag_links"
    ADD FOREIGN KEY ("reference_id") REFERENCES "purchase_references" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_purchase_tag_links_reference" ON "purchase_tag_links" ("reference_id");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS purchase_tag_links;
DROP TABLE IF EXISTS purchase_category_links;
DROP TABLE IF EXISTS purchases;
DROP TABLE IF EXISTS purchase_references;

-- +goose StatementEnd
