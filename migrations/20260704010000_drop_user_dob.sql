-- +goose Up
ALTER TABLE "users" DROP COLUMN IF EXISTS "date_of_birth";

-- +goose Down
ALTER TABLE "users" ADD COLUMN "date_of_birth" date;
