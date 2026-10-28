-- +goose Up
-- +goose StatementBegin
-- A user may attach a single profile picture (avatar), uploaded manually and
-- replaced on each new upload. The blob lives in the storage backend under
-- avatar_key; avatar_mime is kept so the download endpoint can advertise the
-- right Content-Type. Both NULL = no avatar.
ALTER TABLE "users" ADD COLUMN IF NOT EXISTS "avatar_key" text;
ALTER TABLE "users" ADD COLUMN IF NOT EXISTS "avatar_mime" text;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "users" DROP COLUMN IF EXISTS "avatar_key";
ALTER TABLE "users" DROP COLUMN IF EXISTS "avatar_mime";
-- +goose StatementEnd
