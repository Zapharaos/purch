-- +goose Up
-- +goose StatementBegin
-- New payment account kinds: current account (compte courant, only the last 4
-- characters of the IBAN are ever stored) and e-wallet balance (PayPal…).
ALTER TABLE "payment_accounts" DROP CONSTRAINT "payment_accounts_kind_check";
ALTER TABLE "payment_accounts"
    ADD CONSTRAINT "payment_accounts_kind_check" CHECK ("kind" IN ('bank', 'card', 'current', 'wallet'));

-- How a payment was made: card, direct debit / transfer on a current account,
-- wallet balance… ('' = unspecified). auto_generated: created from the
-- subscription's default breakdown and never edited by the user since (only
-- such payments are recomputed when an occurrence amount changes).
ALTER TABLE "purchase_payments"
    ADD COLUMN "channel"        varchar(20) NOT NULL DEFAULT '',
    ADD COLUMN "auto_generated" boolean     NOT NULL DEFAULT false,
    ADD CONSTRAINT "purchase_payments_channel_check"
        CHECK ("channel" IN ('', 'card', 'direct_debit', 'transfer', 'wallet', 'cash', 'other'));

-- Default payment breakdown applied to each generated occurrence:
-- [{"accountId": uuid|null, "channel": "...", "amountCents": n (0 = remaining)}]
ALTER TABLE "purchase_subscriptions"
    ADD COLUMN "payment_splits" jsonb NOT NULL DEFAULT '[]'::jsonb;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "purchase_subscriptions" DROP COLUMN IF EXISTS "payment_splits";
ALTER TABLE "purchase_payments" DROP CONSTRAINT IF EXISTS "purchase_payments_channel_check";
ALTER TABLE "purchase_payments" DROP COLUMN IF EXISTS "auto_generated", DROP COLUMN IF EXISTS "channel";
DELETE FROM "payment_accounts" WHERE "kind" IN ('current', 'wallet');
ALTER TABLE "payment_accounts" DROP CONSTRAINT "payment_accounts_kind_check";
ALTER TABLE "payment_accounts" ADD CONSTRAINT "payment_accounts_kind_check" CHECK ("kind" IN ('bank', 'card'));
-- +goose StatementEnd
