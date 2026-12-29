-- +goose Up
-- A blocked account keeps its data, but every access to it is refused.
ALTER TABLE "users" ADD COLUMN "blocked_at" timestamptz;

-- +goose Down
ALTER TABLE "users" DROP COLUMN "blocked_at";
