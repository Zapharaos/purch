-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Refunds, resales and debts (reimbursements) work the same way: each one can
-- target a specific article of the purchase and carry a quantity (e.g. 2 of the
-- 5 units of an article refunded). quantity NULL = the whole article / order,
-- which keeps every existing row valid.
--
-- Debts gain item_id (ON DELETE SET NULL, like refunds: financial history).
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "purchase_refunds"
    ADD COLUMN "quantity" integer CONSTRAINT "purchase_refunds_quantity_check" CHECK ("quantity" IS NULL OR "quantity" > 0);

ALTER TABLE "purchase_resales"
    ADD COLUMN "quantity" integer CONSTRAINT "purchase_resales_quantity_check" CHECK ("quantity" IS NULL OR "quantity" > 0);

ALTER TABLE "purchase_reimbursements"
    ADD COLUMN "item_id"  uuid REFERENCES "purchase_items" ("id") ON DELETE SET NULL,
    ADD COLUMN "quantity" integer CONSTRAINT "purchase_reimbursements_quantity_check" CHECK ("quantity" IS NULL OR "quantity" > 0);
CREATE INDEX "idx_purchase_reimbursements_item" ON "purchase_reimbursements" ("item_id") WHERE "item_id" IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS "idx_purchase_reimbursements_item";
ALTER TABLE "purchase_reimbursements" DROP COLUMN IF EXISTS "quantity", DROP COLUMN IF EXISTS "item_id";
ALTER TABLE "purchase_resales" DROP COLUMN IF EXISTS "quantity";
ALTER TABLE "purchase_refunds" DROP COLUMN IF EXISTS "quantity";

-- +goose StatementEnd
