-- +goose Up
-- +goose StatementBegin

-- A document uploaded without a type is an invoice by default (was "other").
ALTER TABLE "purchase_attachments" ALTER COLUMN "type" SET DEFAULT 'invoice';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "purchase_attachments" ALTER COLUMN "type" SET DEFAULT 'other';

-- +goose StatementEnd
