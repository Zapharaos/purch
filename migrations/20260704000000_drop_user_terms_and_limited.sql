-- +goose Up
-- Remove terms acceptance tracking and account restriction fields.
-- Terms are not relevant for a self-hosted personal purchase tracker.
-- Account restriction (limited_at) had no use case in this application.
ALTER TABLE "users"
    DROP COLUMN IF EXISTS "terms_id",
    DROP COLUMN IF EXISTS "terms_accepted_at",
    DROP COLUMN IF EXISTS "limited_at";

-- +goose Down
ALTER TABLE "users"
    ADD COLUMN "terms_id"          uuid,
    ADD COLUMN "terms_accepted_at" timestamptz,
    ADD COLUMN "limited_at"        timestamptz;
