-- +goose Up
-- +goose StatementBegin
-- Optional logo (SVG/PNG/JPEG/GIF) on a bank or card; bytes live in storage.
ALTER TABLE "payment_accounts"
    ADD COLUMN "logo_storage_key" varchar(255) NOT NULL DEFAULT '',
    ADD COLUMN "logo_mime_type"   varchar(120) NOT NULL DEFAULT '',
    ADD COLUMN "updated_at"       timestamptz  NOT NULL DEFAULT (NOW());
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "payment_accounts"
    DROP COLUMN IF EXISTS "updated_at",
    DROP COLUMN IF EXISTS "logo_mime_type",
    DROP COLUMN IF EXISTS "logo_storage_key";
-- +goose StatementEnd
