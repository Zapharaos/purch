-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Purchase decomposition: line items + adjustments
--
-- A purchase's price is now built from its items (quantity × unit price) and its
-- adjustments (shipping, tax, discount, gift card). The purchases.price_cents and
-- purchases.retail_price_cents columns become CACHED totals recomputed on every
-- write, so Stats / price filters / sorting keep working unchanged.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_items"
(
    "id"                      uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "purchase_id"             uuid             NOT NULL,
    "user_id"                 uuid             NOT NULL,
    "label"                   varchar(200)     NOT NULL DEFAULT '',
    "quantity"                integer          NOT NULL DEFAULT 1,
    "unit_price_cents"        bigint           NOT NULL DEFAULT 0,
    "retail_unit_price_cents" bigint           NOT NULL DEFAULT 0,
    "position"                integer          NOT NULL DEFAULT 0,
    "created_at"              timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_items_quantity_check" CHECK ("quantity" > 0)
);

ALTER TABLE "purchase_items"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_items"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_purchase_items_purchase" ON "purchase_items" ("purchase_id");

CREATE TABLE "purchase_adjustments"
(
    "id"           uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "purchase_id"  uuid             NOT NULL,
    "user_id"      uuid             NOT NULL,
    "item_id"      uuid,  -- NULL = applies to the whole purchase
    "type"         varchar(16)      NOT NULL,
    "label"        varchar(200)     NOT NULL DEFAULT '',
    "amount_cents" bigint,
    "percent"      double precision,
    "tax_included" boolean          NOT NULL DEFAULT false,
    "position"     integer          NOT NULL DEFAULT 0,
    "created_at"   timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_adjustments_type_check"
        CHECK ("type" IN ('shipping', 'tax', 'discount', 'gift_card')),
    CONSTRAINT "purchase_adjustments_amount_or_percent_check"
        CHECK (("amount_cents" IS NULL) <> ("percent" IS NULL))
);

ALTER TABLE "purchase_adjustments"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_adjustments"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_adjustments"
    ADD FOREIGN KEY ("item_id") REFERENCES "purchase_items" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_purchase_adjustments_purchase" ON "purchase_adjustments" ("purchase_id");

-- Backfill: turn every existing purchase into a single line item carrying its
-- current price/retail, so the cached totals stay identical.
INSERT INTO "purchase_items" ("purchase_id", "user_id", "label", "quantity", "unit_price_cents", "retail_unit_price_cents")
SELECT "id", "user_id", "label", 1, "price_cents", "retail_price_cents"
FROM "purchases";

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS "purchase_adjustments";
DROP TABLE IF EXISTS "purchase_items";

-- +goose StatementEnd
