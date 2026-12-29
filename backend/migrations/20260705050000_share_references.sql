-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Shared references (brands, platforms, brokers, payment methods)
--
-- These reference kinds move from the per-user `purchase_references` table to a
-- single application-wide catalog `shared_references` (crowd-sourced: any user can
-- find-or-create by name; admins manage the full CRUD). Categories and tags stay
-- private in `purchase_references`.
--
-- brand / platform / broker remain single-valued FKs on purchases/subscriptions.
-- payment_method (previously free text) becomes a many-to-many relation via link
-- tables, so a purchase can carry several payment methods.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "shared_references"
(
    "id"         uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "kind"       varchar(16)      NOT NULL,
    "name"       varchar(120)     NOT NULL,
    "updated_at" timestamptz      NOT NULL DEFAULT (NOW()),
    "created_at" timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "shared_references_kind_check"
        CHECK ("kind" IN ('brand', 'platform', 'broker', 'payment_method'))
);

-- Application-wide case-insensitive uniqueness per kind.
CREATE UNIQUE INDEX "idx_shared_references_unique"
    ON "shared_references" ("kind", lower("name"));

-- Seed brand/platform/broker from existing per-user references, deduplicated
-- globally on (kind, lower(name)).
INSERT INTO "shared_references" ("kind", "name")
SELECT DISTINCT ON ("kind", lower("name")) "kind", "name"
FROM "purchase_references"
WHERE "kind" IN ('brand', 'platform', 'broker')
ORDER BY "kind", lower("name"), "created_at";

-- Seed payment methods from the existing free-text columns.
INSERT INTO "shared_references" ("kind", "name")
SELECT DISTINCT ON (lower(pm)) 'payment_method', pm
FROM (
    SELECT "payment_method" AS pm FROM "purchases" WHERE "payment_method" <> ''
    UNION ALL
    SELECT "payment_method" AS pm FROM "purchase_subscriptions" WHERE "payment_method" <> ''
) all_pm
ORDER BY lower(pm)
ON CONFLICT ("kind", lower("name")) DO NOTHING;

-- Many-to-many payment method link tables (mirror the category/tag link tables).
CREATE TABLE "purchase_payment_method_links"
(
    "purchase_id"  uuid NOT NULL,
    "reference_id" uuid NOT NULL,
    PRIMARY KEY ("purchase_id", "reference_id")
);
ALTER TABLE "purchase_payment_method_links"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_payment_method_links"
    ADD FOREIGN KEY ("reference_id") REFERENCES "shared_references" ("id") ON DELETE CASCADE;
CREATE INDEX "idx_purchase_payment_method_links_reference"
    ON "purchase_payment_method_links" ("reference_id");

CREATE TABLE "subscription_payment_method_links"
(
    "subscription_id" uuid NOT NULL,
    "reference_id"    uuid NOT NULL,
    PRIMARY KEY ("subscription_id", "reference_id")
);
ALTER TABLE "subscription_payment_method_links"
    ADD FOREIGN KEY ("subscription_id") REFERENCES "purchase_subscriptions" ("id") ON DELETE CASCADE;
ALTER TABLE "subscription_payment_method_links"
    ADD FOREIGN KEY ("reference_id") REFERENCES "shared_references" ("id") ON DELETE CASCADE;
CREATE INDEX "idx_subscription_payment_method_links_reference"
    ON "subscription_payment_method_links" ("reference_id");

-- Repoint the single-valued brand/platform/broker FKs from the old per-user rows
-- to the deduplicated shared rows (drop old FK constraints on purchases first;
-- purchase_subscriptions never had FK constraints on these columns).
ALTER TABLE "purchases" DROP CONSTRAINT IF EXISTS "purchases_brand_id_fkey";
ALTER TABLE "purchases" DROP CONSTRAINT IF EXISTS "purchases_platform_id_fkey";
ALTER TABLE "purchases" DROP CONSTRAINT IF EXISTS "purchases_broker_id_fkey";

UPDATE "purchases" p SET "brand_id" = sr.id
FROM "purchase_references" old
    JOIN "shared_references" sr ON sr.kind = old.kind AND lower(sr.name) = lower(old.name)
WHERE p.brand_id = old.id AND old.kind = 'brand';
UPDATE "purchases" p SET "platform_id" = sr.id
FROM "purchase_references" old
    JOIN "shared_references" sr ON sr.kind = old.kind AND lower(sr.name) = lower(old.name)
WHERE p.platform_id = old.id AND old.kind = 'platform';
UPDATE "purchases" p SET "broker_id" = sr.id
FROM "purchase_references" old
    JOIN "shared_references" sr ON sr.kind = old.kind AND lower(sr.name) = lower(old.name)
WHERE p.broker_id = old.id AND old.kind = 'broker';

UPDATE "purchase_subscriptions" s SET "brand_id" = sr.id
FROM "purchase_references" old
    JOIN "shared_references" sr ON sr.kind = old.kind AND lower(sr.name) = lower(old.name)
WHERE s.brand_id = old.id AND old.kind = 'brand';
UPDATE "purchase_subscriptions" s SET "platform_id" = sr.id
FROM "purchase_references" old
    JOIN "shared_references" sr ON sr.kind = old.kind AND lower(sr.name) = lower(old.name)
WHERE s.platform_id = old.id AND old.kind = 'platform';
UPDATE "purchase_subscriptions" s SET "broker_id" = sr.id
FROM "purchase_references" old
    JOIN "shared_references" sr ON sr.kind = old.kind AND lower(sr.name) = lower(old.name)
WHERE s.broker_id = old.id AND old.kind = 'broker';

ALTER TABLE "purchases"
    ADD FOREIGN KEY ("brand_id") REFERENCES "shared_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("platform_id") REFERENCES "shared_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("broker_id") REFERENCES "shared_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchase_subscriptions"
    ADD FOREIGN KEY ("brand_id") REFERENCES "shared_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchase_subscriptions"
    ADD FOREIGN KEY ("platform_id") REFERENCES "shared_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchase_subscriptions"
    ADD FOREIGN KEY ("broker_id") REFERENCES "shared_references" ("id") ON DELETE SET NULL;

-- Migrate the free-text payment methods into the new link tables.
INSERT INTO "purchase_payment_method_links" ("purchase_id", "reference_id")
SELECT p.id, sr.id
FROM "purchases" p
    JOIN "shared_references" sr ON sr.kind = 'payment_method' AND lower(sr.name) = lower(p.payment_method)
WHERE p.payment_method <> ''
ON CONFLICT DO NOTHING;

INSERT INTO "subscription_payment_method_links" ("subscription_id", "reference_id")
SELECT s.id, sr.id
FROM "purchase_subscriptions" s
    JOIN "shared_references" sr ON sr.kind = 'payment_method' AND lower(sr.name) = lower(s.payment_method)
WHERE s.payment_method <> ''
ON CONFLICT DO NOTHING;

-- Drop the now-unused free-text columns.
ALTER TABLE "purchases" DROP COLUMN "payment_method";
ALTER TABLE "purchase_subscriptions" DROP COLUMN "payment_method";

-- Remove the migrated kinds from the private table and restrict it to category/tag.
DELETE FROM "purchase_references" WHERE "kind" IN ('brand', 'platform', 'broker');
ALTER TABLE "purchase_references" DROP CONSTRAINT IF EXISTS "purchase_references_kind_check";
ALTER TABLE "purchase_references"
    ADD CONSTRAINT "purchase_references_kind_check" CHECK ("kind" IN ('category', 'tag'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- Best-effort reversal. Note: the global deduplication and the many-to-many
-- payment methods are NOT perfectly reversible — only the first linked payment
-- method is restored to the free-text column, and shared brand/platform/broker
-- rows are recreated per user from the purchases/subscriptions that reference them.

-- Restore the free-text payment_method columns.
ALTER TABLE "purchases" ADD COLUMN "payment_method" varchar(60) NOT NULL DEFAULT '';
ALTER TABLE "purchase_subscriptions" ADD COLUMN "payment_method" varchar(60) NOT NULL DEFAULT '';

UPDATE "purchases" p SET "payment_method" = sr.name
FROM "purchase_payment_method_links" l
    JOIN "shared_references" sr ON sr.id = l.reference_id
WHERE l.purchase_id = p.id;
UPDATE "purchase_subscriptions" s SET "payment_method" = sr.name
FROM "subscription_payment_method_links" l
    JOIN "shared_references" sr ON sr.id = l.reference_id
WHERE l.subscription_id = s.id;

DROP TABLE IF EXISTS "subscription_payment_method_links";
DROP TABLE IF EXISTS "purchase_payment_method_links";

-- Re-open the private kind check so brand/platform/broker can be recreated there.
ALTER TABLE "purchase_references" DROP CONSTRAINT IF EXISTS "purchase_references_kind_check";
ALTER TABLE "purchase_references"
    ADD CONSTRAINT "purchase_references_kind_check"
        CHECK ("kind" IN ('brand', 'platform', 'broker', 'category', 'tag'));

-- Recreate per-user brand/platform/broker references from the shared rows actually
-- referenced by each user's purchases and subscriptions.
INSERT INTO "purchase_references" ("user_id", "kind", "name", "color", "updated_at", "created_at")
SELECT DISTINCT u.user_id, sr.kind, sr.name, '', NOW(), NOW()
FROM (
    SELECT user_id, brand_id AS ref_id FROM "purchases" WHERE brand_id IS NOT NULL
    UNION SELECT user_id, platform_id FROM "purchases" WHERE platform_id IS NOT NULL
    UNION SELECT user_id, broker_id FROM "purchases" WHERE broker_id IS NOT NULL
    UNION SELECT user_id, brand_id FROM "purchase_subscriptions" WHERE brand_id IS NOT NULL
    UNION SELECT user_id, platform_id FROM "purchase_subscriptions" WHERE platform_id IS NOT NULL
    UNION SELECT user_id, broker_id FROM "purchase_subscriptions" WHERE broker_id IS NOT NULL
) u
    JOIN "shared_references" sr ON sr.id = u.ref_id
WHERE sr.kind IN ('brand', 'platform', 'broker')
ON CONFLICT ("user_id", "kind", lower("name")) DO NOTHING;

-- Repoint the FKs back to the per-user references.
ALTER TABLE "purchases" DROP CONSTRAINT IF EXISTS "purchases_brand_id_fkey";
ALTER TABLE "purchases" DROP CONSTRAINT IF EXISTS "purchases_platform_id_fkey";
ALTER TABLE "purchases" DROP CONSTRAINT IF EXISTS "purchases_broker_id_fkey";
ALTER TABLE "purchase_subscriptions" DROP CONSTRAINT IF EXISTS "purchase_subscriptions_brand_id_fkey";
ALTER TABLE "purchase_subscriptions" DROP CONSTRAINT IF EXISTS "purchase_subscriptions_platform_id_fkey";
ALTER TABLE "purchase_subscriptions" DROP CONSTRAINT IF EXISTS "purchase_subscriptions_broker_id_fkey";

UPDATE "purchases" p SET "brand_id" = ur.id
FROM "shared_references" sr
    JOIN "purchase_references" ur ON ur.kind = sr.kind AND lower(ur.name) = lower(sr.name)
WHERE p.brand_id = sr.id AND sr.kind = 'brand' AND ur.user_id = p.user_id;
UPDATE "purchases" p SET "platform_id" = ur.id
FROM "shared_references" sr
    JOIN "purchase_references" ur ON ur.kind = sr.kind AND lower(ur.name) = lower(sr.name)
WHERE p.platform_id = sr.id AND sr.kind = 'platform' AND ur.user_id = p.user_id;
UPDATE "purchases" p SET "broker_id" = ur.id
FROM "shared_references" sr
    JOIN "purchase_references" ur ON ur.kind = sr.kind AND lower(ur.name) = lower(sr.name)
WHERE p.broker_id = sr.id AND sr.kind = 'broker' AND ur.user_id = p.user_id;

UPDATE "purchase_subscriptions" s SET "brand_id" = ur.id
FROM "shared_references" sr
    JOIN "purchase_references" ur ON ur.kind = sr.kind AND lower(ur.name) = lower(sr.name)
WHERE s.brand_id = sr.id AND sr.kind = 'brand' AND ur.user_id = s.user_id;
UPDATE "purchase_subscriptions" s SET "platform_id" = ur.id
FROM "shared_references" sr
    JOIN "purchase_references" ur ON ur.kind = sr.kind AND lower(ur.name) = lower(sr.name)
WHERE s.platform_id = sr.id AND sr.kind = 'platform' AND ur.user_id = s.user_id;
UPDATE "purchase_subscriptions" s SET "broker_id" = ur.id
FROM "shared_references" sr
    JOIN "purchase_references" ur ON ur.kind = sr.kind AND lower(ur.name) = lower(sr.name)
WHERE s.broker_id = sr.id AND sr.kind = 'broker' AND ur.user_id = s.user_id;

ALTER TABLE "purchases"
    ADD FOREIGN KEY ("brand_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("platform_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;
ALTER TABLE "purchases"
    ADD FOREIGN KEY ("broker_id") REFERENCES "purchase_references" ("id") ON DELETE SET NULL;

DROP TABLE IF EXISTS "shared_references";

-- +goose StatementEnd
