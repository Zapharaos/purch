-- +goose Up
-- +goose StatementBegin

-- More document types (delivery note, receipt, dispute, warranty) and a free
-- label, used to name an "other" document ("Devis", "Photo du colis"…).
ALTER TABLE "purchase_attachments" DROP CONSTRAINT IF EXISTS "purchase_attachments_type_check";
ALTER TABLE "purchase_attachments" ADD CONSTRAINT "purchase_attachments_type_check"
    CHECK ("type" IN ('invoice', 'receipt', 'delivery_note', 'payment_proof', 'cashback_proof',
                      'dispute', 'warranty', 'image', 'other'));
ALTER TABLE "purchase_attachments" ADD COLUMN IF NOT EXISTS "label" varchar(80) NOT NULL DEFAULT '';

-- Cover image of a notebook (stored like the payment account logos).
ALTER TABLE "notebooks"
    ADD COLUMN IF NOT EXISTS "image_storage_key" text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS "image_mime_type"   text NOT NULL DEFAULT '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "notebooks" DROP COLUMN IF EXISTS "image_storage_key", DROP COLUMN IF EXISTS "image_mime_type";
ALTER TABLE "purchase_attachments" DROP COLUMN IF EXISTS "label";
UPDATE "purchase_attachments" SET "type" = 'other'
    WHERE "type" IN ('receipt', 'delivery_note', 'dispute', 'warranty');
ALTER TABLE "purchase_attachments" DROP CONSTRAINT IF EXISTS "purchase_attachments_type_check";
ALTER TABLE "purchase_attachments" ADD CONSTRAINT "purchase_attachments_type_check"
    CHECK ("type" IN ('invoice', 'payment_proof', 'cashback_proof', 'image', 'other'));

-- +goose StatementEnd
