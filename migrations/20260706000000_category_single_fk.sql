-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Category becomes a single-valued "collection"
--
-- A purchase (and a subscription) now belongs to at most ONE category, expressed
-- as a nullable FK column instead of the previous many-to-many link tables. Tags
-- stay many-to-many. Existing multi-category rows keep a single, deterministically
-- chosen category (lowest reference_id); any extra links are dropped.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "purchases" ADD COLUMN "category_id" uuid;
ALTER TABLE "purchase_subscriptions" ADD COLUMN "category_id" uuid;

-- Backfill: pick one category per parent (deterministic: smallest reference_id).
UPDATE "purchases" p SET "category_id" = l.reference_id
FROM (
    SELECT DISTINCT ON ("purchase_id") "purchase_id", "reference_id"
    FROM "purchase_category_links"
    ORDER BY "purchase_id", "reference_id"
) l
WHERE l."purchase_id" = p."id";

UPDATE "purchase_subscriptions" s SET "category_id" = l.reference_id
FROM (
    SELECT DISTINCT ON ("subscription_id") "subscription_id", "reference_id"
    FROM "subscription_category_links"
    ORDER BY "subscription_id", "reference_id"
) l
WHERE l."subscription_id" = s."id";

ALTER TABLE "purchases"
    ADD FOREIGN KEY ("category_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchase_subscriptions"
    ADD FOREIGN KEY ("category_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_purchases_user_category" ON "purchases" ("user_id", "category_id");

DROP TABLE IF EXISTS "purchase_category_links";
DROP TABLE IF EXISTS "subscription_category_links";

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- Recreate the many-to-many link tables (mirrors the original schema).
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
CREATE INDEX "idx_subscription_category_links_reference" ON "subscription_category_links" ("reference_id");

-- Restore the single category as a link row.
INSERT INTO "purchase_category_links" ("purchase_id", "reference_id")
SELECT "id", "category_id" FROM "purchases" WHERE "category_id" IS NOT NULL;

INSERT INTO "subscription_category_links" ("subscription_id", "reference_id")
SELECT "id", "category_id" FROM "purchase_subscriptions" WHERE "category_id" IS NOT NULL;

DROP INDEX IF EXISTS "idx_purchases_user_category";
ALTER TABLE "purchases" DROP COLUMN "category_id";
ALTER TABLE "purchase_subscriptions" DROP COLUMN "category_id";

-- +goose StatementEnd
