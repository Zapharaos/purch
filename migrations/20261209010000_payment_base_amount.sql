-- +goose Up
-- +goose StatementBegin

-- base_amount_cents is the amount a payment really cost in the user's base
-- currency (read from the bank statement) when the purchase is in a foreign
-- currency. NULL = unknown: the UI estimates it at the purchase's rate.
ALTER TABLE "purchase_payments" ADD COLUMN "base_amount_cents" bigint
    CHECK ("base_amount_cents" IS NULL OR "base_amount_cents" > 0);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "purchase_payments" DROP COLUMN "base_amount_cents";
-- +goose StatementEnd
