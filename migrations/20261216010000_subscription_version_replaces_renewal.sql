-- +goose Up
-- +goose StatementBegin

-- A version can replace the renewal scheduled just before its date (the renewal
-- moved, e.g. 28/11 -> 01/12) instead of adding an occurrence after it.
ALTER TABLE "subscription_versions" ADD COLUMN "replaces_renewal" BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "subscription_versions" DROP COLUMN "replaces_renewal";

-- +goose StatementEnd
