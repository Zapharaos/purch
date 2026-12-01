-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Per-item details
--
-- Within one order, articles can differ in brand, status, delivery, warranty,
-- cashback, link and refund expectation. Each item can now carry its own value;
-- NULL / '' means "same as the order" (the purchase-level column).
--
-- Item pictures are purchase attachments of type 'image' tied to an item
-- (item_id, cascade-deleted with the item). Items are now updated in place by id
-- on save, so their pictures and refunds survive edits.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "purchase_items"
    ADD COLUMN IF NOT EXISTS "brand_id"           uuid         NULL REFERENCES "shared_references" ("id") ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS "status"             varchar(24)  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS "cashback_cents"     bigint       NULL,
    ADD COLUMN IF NOT EXISTS "cashback_status"    varchar(24)  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS "delivery_date"      date         NULL,
    ADD COLUMN IF NOT EXISTS "return_deadline"    date         NULL,
    ADD COLUMN IF NOT EXISTS "warranty_until"     date         NULL,
    ADD COLUMN IF NOT EXISTS "expected_refund_at" date         NULL,
    ADD COLUMN IF NOT EXISTS "link"               varchar(2048) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS "note"               text         NOT NULL DEFAULT '';

ALTER TABLE "purchase_attachments"
    ADD COLUMN IF NOT EXISTS "item_id" uuid NULL REFERENCES "purchase_items" ("id") ON DELETE CASCADE;

ALTER TABLE "purchase_attachments" DROP CONSTRAINT IF EXISTS "purchase_attachments_type_check";
ALTER TABLE "purchase_attachments" ADD CONSTRAINT "purchase_attachments_type_check"
    CHECK ("type" IN ('invoice', 'payment_proof', 'cashback_proof', 'image', 'other'));

CREATE INDEX IF NOT EXISTS "idx_purchase_attachments_item" ON "purchase_attachments" ("item_id") WHERE "item_id" IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM "purchase_attachments" WHERE "type" = 'image';
ALTER TABLE "purchase_attachments" DROP CONSTRAINT IF EXISTS "purchase_attachments_type_check";
ALTER TABLE "purchase_attachments" ADD CONSTRAINT "purchase_attachments_type_check"
    CHECK ("type" IN ('invoice', 'payment_proof', 'cashback_proof', 'other'));
DROP INDEX IF EXISTS "idx_purchase_attachments_item";
ALTER TABLE "purchase_attachments" DROP COLUMN IF EXISTS "item_id";

ALTER TABLE "purchase_items"
    DROP COLUMN IF EXISTS "note",
    DROP COLUMN IF EXISTS "link",
    DROP COLUMN IF EXISTS "expected_refund_at",
    DROP COLUMN IF EXISTS "warranty_until",
    DROP COLUMN IF EXISTS "return_deadline",
    DROP COLUMN IF EXISTS "delivery_date",
    DROP COLUMN IF EXISTS "cashback_status",
    DROP COLUMN IF EXISTS "cashback_cents",
    DROP COLUMN IF EXISTS "status",
    DROP COLUMN IF EXISTS "brand_id";

-- +goose StatementEnd
