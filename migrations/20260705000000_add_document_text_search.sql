-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Full-text search over attachment content
--
-- Text is extracted from uploaded documents (pdftotext, and optionally OCR) by a
-- background worker and stored in `extracted_text`. The GIN index on the two-arg
-- to_tsvector('simple', …) form (which is IMMUTABLE, unlike the one-arg form)
-- makes the content searchable without a materialized tsvector column or trigger.
--
-- text_status ∈ (pending, done, unsupported, failed). Existing rows default to
-- 'pending' and are (re)processed by the worker's startup backfill.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "purchase_attachments"
    ADD COLUMN "extracted_text"    text,
    ADD COLUMN "text_status"       varchar(16) NOT NULL DEFAULT 'pending',
    ADD COLUMN "text_extracted_at" timestamptz,
    ADD COLUMN "text_error"        text;

CREATE INDEX "idx_purchase_attachments_fts"
    ON "purchase_attachments"
    USING GIN (to_tsvector('simple', coalesce("extracted_text", '')));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS "idx_purchase_attachments_fts";
ALTER TABLE "purchase_attachments"
    DROP COLUMN IF EXISTS "extracted_text",
    DROP COLUMN IF EXISTS "text_status",
    DROP COLUMN IF EXISTS "text_extracted_at",
    DROP COLUMN IF EXISTS "text_error";

-- +goose StatementEnd
