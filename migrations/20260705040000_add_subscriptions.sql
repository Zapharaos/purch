-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Subscriptions (recurring purchase templates)
--
-- A subscription describes a recurring charge; a background job generates a
-- purchase for each due occurrence and advances next_occurrence_at. Generated
-- purchases carry subscription_id so their origin is traceable.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_subscriptions"
(
    "id"                 uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"            uuid             NOT NULL,
    "label"              varchar(200)     NOT NULL DEFAULT '',
    "brand_id"           uuid,
    "platform_id"        uuid,
    "broker_id"          uuid,
    "currency"           varchar(3)       NOT NULL DEFAULT 'EUR',
    "amount_cents"       bigint           NOT NULL DEFAULT 0,
    "retail_price_cents" bigint           NOT NULL DEFAULT 0,
    "cashback_cents"     bigint           NOT NULL DEFAULT 0,
    "interval_unit"      varchar(8)       NOT NULL,
    "interval_count"     integer          NOT NULL DEFAULT 1,
    "next_occurrence_at" date             NOT NULL,
    "end_at"             date,
    "active"             boolean          NOT NULL DEFAULT true,
    "payment_method"     varchar(60)      NOT NULL DEFAULT '',
    "link"               text             NOT NULL DEFAULT '',
    "note"               text             NOT NULL DEFAULT '',
    "last_generated_at"  date,
    "updated_at"         timestamptz      NOT NULL,
    "created_at"         timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_subscriptions_interval_unit_check"
        CHECK ("interval_unit" IN ('day', 'week', 'month', 'year')),
    CONSTRAINT "purchase_subscriptions_interval_count_check" CHECK ("interval_count" > 0),
    CONSTRAINT "purchase_subscriptions_amount_check" CHECK ("amount_cents" >= 0)
);

ALTER TABLE "purchase_subscriptions"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_purchase_subscriptions_user" ON "purchase_subscriptions" ("user_id");
CREATE INDEX "idx_purchase_subscriptions_next" ON "purchase_subscriptions" ("next_occurrence_at");

CREATE TABLE "subscription_category_links"
(
    "subscription_id" uuid NOT NULL,
    "reference_id"    uuid NOT NULL,
    PRIMARY KEY ("subscription_id", "reference_id")
);
ALTER TABLE "subscription_category_links"
    ADD FOREIGN KEY ("subscription_id") REFERENCES "purchase_subscriptions" ("id") ON DELETE CASCADE;
ALTER TABLE "subscription_category_links"
    ADD FOREIGN KEY ("reference_id") REFERENCES "purchase_references" ("id") ON DELETE CASCADE;

CREATE TABLE "subscription_tag_links"
(
    "subscription_id" uuid NOT NULL,
    "reference_id"    uuid NOT NULL,
    PRIMARY KEY ("subscription_id", "reference_id")
);
ALTER TABLE "subscription_tag_links"
    ADD FOREIGN KEY ("subscription_id") REFERENCES "purchase_subscriptions" ("id") ON DELETE CASCADE;
ALTER TABLE "subscription_tag_links"
    ADD FOREIGN KEY ("reference_id") REFERENCES "purchase_references" ("id") ON DELETE CASCADE;

-- Link generated purchases back to their subscription.
ALTER TABLE "purchases"
    ADD COLUMN "subscription_id" uuid;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("subscription_id") REFERENCES "purchase_subscriptions" ("id") ON DELETE SET NULL;
CREATE INDEX "idx_purchases_subscription" ON "purchases" ("subscription_id");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS "idx_purchases_subscription";
ALTER TABLE "purchases" DROP COLUMN IF EXISTS "subscription_id";
DROP TABLE IF EXISTS "subscription_tag_links";
DROP TABLE IF EXISTS "subscription_category_links";
DROP TABLE IF EXISTS "purchase_subscriptions";

-- +goose StatementEnd
