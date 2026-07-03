-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Purchase attachments (invoices, payment/cashback proofs, …)
--
-- File bytes live in the configured object/disk storage under `storage_key`; only
-- metadata is kept here. user_id is denormalized from the parent purchase so
-- ownership checks and the storage path can be derived without a join.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_attachments"
(
    "id"          uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "purchase_id" uuid             NOT NULL,
    "user_id"     uuid             NOT NULL,
    "type"        varchar(24)      NOT NULL DEFAULT 'other',
    "file_name"   varchar(255)     NOT NULL,
    "storage_key" varchar(255)     NOT NULL,
    "mime_type"   varchar(120)     NOT NULL DEFAULT '',
    "size_bytes"  bigint           NOT NULL DEFAULT 0,
    "created_at"  timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_attachments_type_check"
        CHECK ("type" IN ('invoice', 'payment_proof', 'cashback_proof', 'other'))
);

ALTER TABLE "purchase_attachments"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_attachments"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_purchase_attachments_purchase" ON "purchase_attachments" ("purchase_id");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS purchase_attachments;

-- +goose StatementEnd
