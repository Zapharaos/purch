-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- In-app notifications (user-facing reminders).
--
-- Deliberately separate from auth_events (a security/audit log): these are
-- per-recipient, mark-as-read items produced by the reminders job (overdue
-- refunds, pending cashbacks, upcoming / generated subscriptions, suspicious
-- logins). No emails are ever sent — delivery is in-app only.
--
-- dedupe_key makes the job idempotent: one reminder per (user, key), never
-- re-emitted. Deleting a notification only hides it (deleted_at) so it is not
-- recreated on the next run; read/hidden rows are purged after the retention
-- period. Resource FKs cascade so a notification never dangles.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "notifications"
(
    "id"              uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"         uuid             NOT NULL,
    "type"            varchar(40)      NOT NULL,
    "purchase_id"     uuid,
    "subscription_id" uuid,
    "data"            jsonb            NOT NULL DEFAULT '{}'::jsonb,
    "dedupe_key"      varchar(160)     NOT NULL,
    "read_at"         timestamptz,
    "deleted_at"      timestamptz,
    "created_at"      timestamptz      NOT NULL DEFAULT (NOW())
);

ALTER TABLE "notifications"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "notifications"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "notifications"
    ADD FOREIGN KEY ("subscription_id") REFERENCES "purchase_subscriptions" ("id") ON DELETE CASCADE;

-- One reminder per (user, dedupe key).
CREATE UNIQUE INDEX "idx_notifications_dedupe"
    ON "notifications" ("user_id", "dedupe_key");
-- Recipient inbox, newest first.
CREATE INDEX "idx_notifications_user_created"
    ON "notifications" ("user_id", "created_at" DESC) WHERE "deleted_at" IS NULL;
-- Fast unread badge count.
CREATE INDEX "idx_notifications_unread"
    ON "notifications" ("user_id") WHERE "read_at" IS NULL AND "deleted_at" IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS "notifications";
-- +goose StatementEnd
