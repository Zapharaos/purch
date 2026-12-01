-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Subscriptions v2: explicit lifecycle (active / paused / cancelled), trial,
-- reminders, household share and price/plan versions. Generated purchases record
-- the occurrence that produced them and can be locked against recomputation.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "purchase_subscriptions"
    ADD COLUMN "start_at"           date,
    ADD COLUMN "status"             varchar(10) NOT NULL DEFAULT 'active',
    ADD COLUMN "paused_at"          date,
    ADD COLUMN "cancelled_at"       date,
    ADD COLUMN "cancel_reason"      text        NOT NULL DEFAULT '',
    ADD COLUMN "trial_end_at"       date,
    ADD COLUMN "remind_days_before" integer     NOT NULL DEFAULT 3,
    ADD COLUMN "share_percent"      integer     NOT NULL DEFAULT 100,
    ADD CONSTRAINT "purchase_subscriptions_status_check"
        CHECK ("status" IN ('active', 'paused', 'cancelled')),
    ADD CONSTRAINT "purchase_subscriptions_share_percent_check"
        CHECK ("share_percent" BETWEEN 1 AND 100),
    ADD CONSTRAINT "purchase_subscriptions_remind_days_check"
        CHECK ("remind_days_before" >= 0);

UPDATE "purchase_subscriptions" s
SET "start_at" = COALESCE(
        (SELECT MIN(p.purchased_at) FROM "purchases" p WHERE p.subscription_id = s.id),
        s.next_occurrence_at),
    "status"   = CASE WHEN s.active THEN 'active' ELSE 'paused' END,
    "paused_at" = CASE WHEN s.active THEN NULL ELSE CURRENT_DATE END;

ALTER TABLE "purchase_subscriptions" ALTER COLUMN "start_at" SET NOT NULL;

CREATE TABLE "subscription_versions"
(
    "id"                 uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "subscription_id"    uuid             NOT NULL REFERENCES "purchase_subscriptions" ("id") ON DELETE CASCADE,
    "effective_from"     date             NOT NULL,
    "plan_label"         varchar(120)     NOT NULL DEFAULT '',
    "amount_cents"       bigint           NOT NULL DEFAULT 0,
    "retail_price_cents" bigint           NOT NULL DEFAULT 0,
    "cashback_cents"     bigint           NOT NULL DEFAULT 0,
    "interval_unit"      varchar(8)       NOT NULL,
    "interval_count"     integer          NOT NULL DEFAULT 1,
    "note"               text             NOT NULL DEFAULT '',
    "updated_at"         timestamptz      NOT NULL DEFAULT (NOW()),
    "created_at"         timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "subscription_versions_interval_unit_check"
        CHECK ("interval_unit" IN ('day', 'week', 'month', 'year')),
    CONSTRAINT "subscription_versions_interval_count_check" CHECK ("interval_count" > 0),
    CONSTRAINT "subscription_versions_amount_check"
        CHECK ("amount_cents" >= 0 AND "retail_price_cents" >= 0 AND "cashback_cents" >= 0),
    CONSTRAINT "uq_subscription_versions_effective" UNIQUE ("subscription_id", "effective_from")
);

INSERT INTO "subscription_versions"
    (subscription_id, effective_from, amount_cents, retail_price_cents, cashback_cents,
     interval_unit, interval_count)
SELECT id, start_at, amount_cents, retail_price_cents, cashback_cents, interval_unit, interval_count
FROM "purchase_subscriptions";

ALTER TABLE "purchases"
    ADD COLUMN "subscription_occurrence" date,
    ADD COLUMN "subscription_locked"     boolean NOT NULL DEFAULT false;

UPDATE "purchases" SET "subscription_occurrence" = "purchased_at" WHERE "subscription_id" IS NOT NULL;

CREATE INDEX "idx_purchases_subscription_occurrence"
    ON "purchases" ("subscription_id", "subscription_occurrence")
    WHERE "subscription_id" IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS "idx_purchases_subscription_occurrence";
ALTER TABLE "purchases"
    DROP COLUMN IF EXISTS "subscription_locked",
    DROP COLUMN IF EXISTS "subscription_occurrence";
DROP TABLE IF EXISTS "subscription_versions";
ALTER TABLE "purchase_subscriptions"
    DROP CONSTRAINT IF EXISTS "purchase_subscriptions_remind_days_check",
    DROP CONSTRAINT IF EXISTS "purchase_subscriptions_share_percent_check",
    DROP CONSTRAINT IF EXISTS "purchase_subscriptions_status_check",
    DROP COLUMN IF EXISTS "share_percent",
    DROP COLUMN IF EXISTS "remind_days_before",
    DROP COLUMN IF EXISTS "trial_end_at",
    DROP COLUMN IF EXISTS "cancel_reason",
    DROP COLUMN IF EXISTS "cancelled_at",
    DROP COLUMN IF EXISTS "paused_at",
    DROP COLUMN IF EXISTS "status",
    DROP COLUMN IF EXISTS "start_at";
-- +goose StatementEnd
