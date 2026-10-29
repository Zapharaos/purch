-- +goose Up
-- +goose StatementBegin
-- After-sales deadlines of a purchase, both optional:
--   * return_deadline : last day the item can be sent back (withdrawal period or
--                       merchant return policy, typically 14–30 days)
--   * warranty_until  : last day the item is covered by the (legal or commercial)
--                       warranty
-- The reminders job warns before each one; the dashboard lists those coming up.
ALTER TABLE "purchases" ADD COLUMN IF NOT EXISTS "return_deadline" date;
ALTER TABLE "purchases" ADD COLUMN IF NOT EXISTS "warranty_until" date;

CREATE INDEX IF NOT EXISTS "idx_purchases_return_deadline"
    ON "purchases" ("return_deadline") WHERE "return_deadline" IS NOT NULL AND "deleted_at" IS NULL;
CREATE INDEX IF NOT EXISTS "idx_purchases_warranty_until"
    ON "purchases" ("warranty_until") WHERE "warranty_until" IS NOT NULL AND "deleted_at" IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS "idx_purchases_warranty_until";
DROP INDEX IF EXISTS "idx_purchases_return_deadline";
ALTER TABLE "purchases" DROP COLUMN IF EXISTS "warranty_until";
ALTER TABLE "purchases" DROP COLUMN IF EXISTS "return_deadline";
-- +goose StatementEnd
