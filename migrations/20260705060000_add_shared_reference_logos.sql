-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Shared reference logos + lock
--
-- A shared reference can carry a single manually-provided logo (SVG or PNG). The
-- bytes live in the configured storage under logo_storage_key; only metadata is
-- kept here (1:1, so inline columns rather than a separate table).
--
-- `locked` lets an admin freeze a validated reference: once true, users can no
-- longer mutate it (e.g. upload/replace its logo). Admins keep full control.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "shared_references"
    ADD COLUMN "logo_storage_key" varchar(255) NOT NULL DEFAULT '',
    ADD COLUMN "logo_mime_type"   varchar(120) NOT NULL DEFAULT '',
    ADD COLUMN "logo_size_bytes"  bigint       NOT NULL DEFAULT 0,
    ADD COLUMN "locked"           boolean      NOT NULL DEFAULT false;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "shared_references"
    DROP COLUMN IF EXISTS "locked",
    DROP COLUMN IF EXISTS "logo_size_bytes",
    DROP COLUMN IF EXISTS "logo_mime_type",
    DROP COLUMN IF EXISTS "logo_storage_key";

-- +goose StatementEnd
