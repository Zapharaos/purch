-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- A resale can now cover several items of a purchase (a bundle sold together),
-- not just one or the whole purchase. purchase_resale_items lists the items a
-- resale covers; no row = the whole purchase. Its net proceeds are allocated on
-- the covered items' share of the price.
--
-- Item links cascade when the item is removed: a resale left with no item falls
-- back to the whole purchase (same as the former item_id ON DELETE SET NULL).
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_resale_items"
(
    "resale_id" uuid NOT NULL REFERENCES "purchase_resales" ("id") ON DELETE CASCADE,
    "item_id"   uuid NOT NULL REFERENCES "purchase_items" ("id") ON DELETE CASCADE,
    PRIMARY KEY ("resale_id", "item_id")
);
CREATE INDEX "idx_purchase_resale_items_item" ON "purchase_resale_items" ("item_id");

INSERT INTO "purchase_resale_items" ("resale_id", "item_id")
SELECT "id", "item_id" FROM "purchase_resales" WHERE "item_id" IS NOT NULL;

ALTER TABLE "purchase_resales" DROP COLUMN "item_id";

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "purchase_resales"
    ADD COLUMN "item_id" uuid REFERENCES "purchase_items" ("id") ON DELETE SET NULL;
UPDATE "purchase_resales" rs SET "item_id" = (
    SELECT ri."item_id" FROM "purchase_resale_items" ri WHERE ri."resale_id" = rs."id" LIMIT 1);
DROP TABLE IF EXISTS "purchase_resale_items";

-- +goose StatementEnd
