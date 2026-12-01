-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Notebooks can file a subscription (NAS cloud backup, domain name, VPN…): the
-- entry then stands for every purchase the subscription generates, past and
-- future, so the project's cost includes its recurring charges.
--
-- An entry targets either a purchase (whole or one item) or a subscription.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "notebook_entries"
    ALTER COLUMN "purchase_id" DROP NOT NULL,
    ADD COLUMN "subscription_id" uuid REFERENCES "purchase_subscriptions" ("id") ON DELETE CASCADE,
    ADD CONSTRAINT "chk_notebook_entries_target" CHECK (
        ("purchase_id" IS NULL) <> ("subscription_id" IS NULL)
        AND ("item_id" IS NULL OR "purchase_id" IS NOT NULL)
    );

CREATE INDEX "idx_notebook_entries_subscription" ON "notebook_entries" ("subscription_id")
    WHERE "subscription_id" IS NOT NULL;
CREATE UNIQUE INDEX "uq_notebook_entries_subscription"
    ON "notebook_entries" ("notebook_id", "subscription_id") WHERE "subscription_id" IS NOT NULL;

-- The whole-purchase index must not treat subscription entries (purchase NULL)
-- as whole-purchase links.
DROP INDEX "uq_notebook_entries_whole";
CREATE UNIQUE INDEX "uq_notebook_entries_whole"
    ON "notebook_entries" ("notebook_id", "purchase_id")
    WHERE "item_id" IS NULL AND "purchase_id" IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM "notebook_entries" WHERE "subscription_id" IS NOT NULL;
DROP INDEX IF EXISTS "uq_notebook_entries_subscription";
DROP INDEX IF EXISTS "idx_notebook_entries_subscription";
DROP INDEX "uq_notebook_entries_whole";
CREATE UNIQUE INDEX "uq_notebook_entries_whole"
    ON "notebook_entries" ("notebook_id", "purchase_id") WHERE "item_id" IS NULL;
ALTER TABLE "notebook_entries"
    DROP CONSTRAINT "chk_notebook_entries_target",
    DROP COLUMN "subscription_id",
    ALTER COLUMN "purchase_id" SET NOT NULL;

-- +goose StatementEnd
