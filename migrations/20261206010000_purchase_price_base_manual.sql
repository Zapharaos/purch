-- +goose Up
-- +goose StatementBegin

-- price_base_manual marks a purchase whose base-currency price (price_base_cents)
-- was entered by the user (e.g. the amount actually debited, read from the bank
-- statement) instead of being estimated from the day's FX rate. A manual value is
-- never overwritten by a re-projection; the implied rate (base / price) is then
-- stored in fx_rate and reused for the retail/cashback projection.
ALTER TABLE "purchases" ADD COLUMN "price_base_manual" boolean NOT NULL DEFAULT false;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "purchases" DROP COLUMN "price_base_manual";
-- +goose StatementEnd
