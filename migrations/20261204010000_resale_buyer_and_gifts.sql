-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Resales: record who bought the item (or the platform it was sold on), and
-- allow a 0 gross amount for an item given away (it still leaves the user's
-- possession, and commission/fees may make the net negative).
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "purchase_resales" ADD COLUMN "buyer" varchar(120) NOT NULL DEFAULT '';
ALTER TABLE "purchase_resales" DROP CONSTRAINT "purchase_resales_amount_check";
ALTER TABLE "purchase_resales" ADD CONSTRAINT "purchase_resales_amount_check" CHECK ("amount_cents" >= 0);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM "purchase_resales" WHERE "amount_cents" = 0;
ALTER TABLE "purchase_resales" DROP CONSTRAINT "purchase_resales_amount_check";
ALTER TABLE "purchase_resales" ADD CONSTRAINT "purchase_resales_amount_check" CHECK ("amount_cents" > 0);
ALTER TABLE "purchase_resales" DROP COLUMN "buyer";

-- +goose StatementEnd
