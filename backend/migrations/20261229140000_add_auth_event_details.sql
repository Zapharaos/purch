-- +goose Up
-- auth_events also records the account and administration changes: whether they worked and on
-- what. The metadata is the route of the request, never what was sent.
ALTER TABLE "auth_events"
    ADD COLUMN "status" varchar(10) NOT NULL DEFAULT 'success' CHECK ("status" IN ('success', 'failure')),
    ADD COLUMN "resource_type" varchar(40),
    ADD COLUMN "resource_id" uuid,
    ADD COLUMN "metadata" jsonb;
UPDATE "auth_events" SET "status" = 'failure' WHERE "event_type" = 'login_failure';

-- +goose Down
ALTER TABLE "auth_events"
    DROP COLUMN "status",
    DROP COLUMN "resource_type",
    DROP COLUMN "resource_id",
    DROP COLUMN "metadata";
