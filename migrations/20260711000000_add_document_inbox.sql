-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Document inbox: purchase drafts created from an uploaded document (invoice PDF,
-- receipt photo) or a forwarded e-mail. A background worker reads the document
-- with an LLM and stores a *suggestion* (prefill for the purchase form); nothing
-- becomes a purchase until the user reviews and saves it, at which point the
-- file is attached to that purchase and the draft is marked done.
--
-- status: processing → ready | failed → done | (row deleted when discarded)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE "document_drafts"
(
    "id"            uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"       uuid             NOT NULL,
    "source"        varchar(16)      NOT NULL, -- upload | email
    "status"        varchar(16)      NOT NULL DEFAULT 'processing',
    "file_name"     text             NOT NULL,
    "mime_type"     varchar(255)     NOT NULL,
    "size_bytes"    bigint           NOT NULL DEFAULT 0,
    "storage_key"   text             NOT NULL,
    "email_from"    text             NOT NULL DEFAULT '',
    "email_subject" text             NOT NULL DEFAULT '',
    "email_date"    timestamptz,
    "email_text"    text             NOT NULL DEFAULT '', -- body of the e-mail, given to the model as context
    "suggestion"    jsonb,
    "model"         varchar(64)      NOT NULL DEFAULT '',
    "error"         text             NOT NULL DEFAULT '',
    "attempts"      integer          NOT NULL DEFAULT 0,
    "purchase_id"   uuid,
    "created_at"    timestamptz      NOT NULL DEFAULT (NOW()),
    "updated_at"    timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "document_drafts_source_check" CHECK ("source" IN ('upload', 'email')),
    CONSTRAINT "document_drafts_status_check" CHECK ("status" IN ('processing', 'ready', 'failed', 'done'))
);

ALTER TABLE "document_drafts"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "document_drafts"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_document_drafts_user_status" ON "document_drafts" ("user_id", "status", "created_at" DESC);
CREATE INDEX "idx_document_drafts_processing" ON "document_drafts" ("created_at") WHERE "status" = 'processing';

-- Personal inbound address: forwarding an e-mail to <local>+<token>@<domain>
-- files it in that user's inbox. The token is secret (unguessable), so a forged
-- sender cannot drop documents into someone else's account; rotating it revokes
-- the previous address.
CREATE TABLE "inbox_tokens"
(
    "user_id"    uuid PRIMARY KEY NOT NULL,
    "token"      varchar(64)      NOT NULL UNIQUE,
    "created_at" timestamptz      NOT NULL DEFAULT (NOW())
);

ALTER TABLE "inbox_tokens"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS "inbox_tokens";
DROP TABLE IF EXISTS "document_drafts";
-- +goose StatementEnd
