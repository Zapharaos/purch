-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Multi-currency analytics via a base currency (historical FX)
--
-- Every monetary amount is stored in its own currency (purchases.currency). To
-- produce a single unified analytics total we project each amount into a per-user
-- BASE currency, converted at the FX rate of the amount's OWN event date and then
-- FROZEN. We never reconvert history at the current rate. This mirrors standard
-- accounting: a foreign-currency transaction is booked at the spot rate on its
-- transaction date and that historical cost does not change.
--
--   * exchange_rates          -- local cache of daily rates (ECB via Frankfurter)
--   * users.base_currency     -- per-user base currency (default EUR)
--   * purchases.*_base_cents  -- frozen projection of each amount into base
--   * purchase_refunds / purchase_resales *_base_cents -- per-event projection
--
-- The original *_cents + currency remain the source of truth; the *_base_cents
-- columns are an additive projection stored ALONGSIDE, never in place.
-- ─────────────────────────────────────────────────────────────────────────────

-- Local cache of exchange rates. One row per (date, from, to). Populated on demand
-- for historical dates and refreshed daily for the current date. rate is the value
-- of 1 unit of from_currency expressed in to_currency on rate_date.
CREATE TABLE "exchange_rates"
(
    "rate_date"     date          NOT NULL,
    "from_currency" varchar(3)    NOT NULL,
    "to_currency"   varchar(3)    NOT NULL,
    "rate"          numeric(18, 8) NOT NULL,
    "source"        varchar(32)   NOT NULL DEFAULT 'frankfurter',
    "created_at"    timestamptz   NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("rate_date", "from_currency", "to_currency"),
    CONSTRAINT "exchange_rates_rate_check" CHECK ("rate" > 0)
);

-- Per-user base currency for analytics conversion. Default EUR (the app default).
ALTER TABLE "users" ADD COLUMN "base_currency" varchar(3) NOT NULL DEFAULT 'EUR';

-- Frozen base-currency projection of a purchase's own amounts, converted at the
-- FX rate of purchased_at. base_currency records which base the projection targets;
-- fx_rate is the rate used (currency -> base_currency) kept for auditability;
-- fx_missing flags purchases whose rate could not be resolved (base cols left NULL).
ALTER TABLE "purchases" ADD COLUMN "base_currency"             varchar(3);
ALTER TABLE "purchases" ADD COLUMN "fx_rate"                   numeric(18, 8);
ALTER TABLE "purchases" ADD COLUMN "fx_missing"               boolean NOT NULL DEFAULT false;
ALTER TABLE "purchases" ADD COLUMN "price_base_cents"          bigint;
ALTER TABLE "purchases" ADD COLUMN "retail_base_cents"         bigint;
ALTER TABLE "purchases" ADD COLUMN "cashback_base_cents"       bigint;
-- Cached sums of the per-event base projections (mirror refunded_cents /
-- resale_proceeds_cents, kept in sync by the same recompute paths).
ALTER TABLE "purchases" ADD COLUMN "refunded_base_cents"       bigint;
ALTER TABLE "purchases" ADD COLUMN "resale_proceeds_base_cents" bigint;

-- Refunds converted at the FX rate of refunded_at (each event on its own date).
ALTER TABLE "purchase_refunds" ADD COLUMN "amount_base_cents" bigint;
ALTER TABLE "purchase_refunds" ADD COLUMN "fx_rate"           numeric(18, 8);

-- Resales: NET proceeds converted at the FX rate of sold_at.
ALTER TABLE "purchase_resales" ADD COLUMN "net_proceeds_base_cents" bigint;
ALTER TABLE "purchase_resales" ADD COLUMN "fx_rate"                 numeric(18, 8);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "purchase_resales" DROP COLUMN "net_proceeds_base_cents";
ALTER TABLE "purchase_resales" DROP COLUMN "fx_rate";

ALTER TABLE "purchase_refunds" DROP COLUMN "amount_base_cents";
ALTER TABLE "purchase_refunds" DROP COLUMN "fx_rate";

ALTER TABLE "purchases" DROP COLUMN "base_currency";
ALTER TABLE "purchases" DROP COLUMN "fx_rate";
ALTER TABLE "purchases" DROP COLUMN "fx_missing";
ALTER TABLE "purchases" DROP COLUMN "price_base_cents";
ALTER TABLE "purchases" DROP COLUMN "retail_base_cents";
ALTER TABLE "purchases" DROP COLUMN "cashback_base_cents";
ALTER TABLE "purchases" DROP COLUMN "refunded_base_cents";
ALTER TABLE "purchases" DROP COLUMN "resale_proceeds_base_cents";

ALTER TABLE "users" DROP COLUMN "base_currency";

DROP TABLE IF EXISTS "exchange_rates";

-- +goose StatementEnd
