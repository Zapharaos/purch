-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Purchase resales
--
-- A resale is a sale event recorded over time: several per purchase, optionally
-- scoped to a single item (item_id) or the whole purchase (item_id NULL) — mirrors
-- purchase_refunds. Each resale carries a gross amount plus the marketplace
-- commission and other fees (shipping…); the NET proceeds = amount − commission −
-- fees. purchases.resale_proceeds_cents caches the SUM of net proceeds so stats can
-- compute realized margin without re-aggregating.
--
-- item_id uses ON DELETE SET NULL (like refunds): resales are financial history;
-- replacing a purchase's items must not erase them.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_resales"
(
    "id"               uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "purchase_id"      uuid             NOT NULL,
    "user_id"          uuid             NOT NULL,
    "item_id"          uuid,  -- NULL = applies to the whole purchase
    "amount_cents"     bigint           NOT NULL, -- gross sale price
    "commission_cents" bigint           NOT NULL DEFAULT 0, -- marketplace commission
    "fees_cents"       bigint           NOT NULL DEFAULT 0, -- shipping / other fees
    "sold_at"          date             NOT NULL DEFAULT CURRENT_DATE,
    "note"             varchar(200)     NOT NULL DEFAULT '',
    "position"         integer          NOT NULL DEFAULT 0,
    "created_at"       timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_resales_amount_check" CHECK ("amount_cents" > 0),
    CONSTRAINT "purchase_resales_commission_check" CHECK ("commission_cents" >= 0),
    CONSTRAINT "purchase_resales_fees_check" CHECK ("fees_cents" >= 0)
);

ALTER TABLE "purchase_resales"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_resales"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_resales"
    ADD FOREIGN KEY ("item_id") REFERENCES "purchase_items" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_purchase_resales_purchase" ON "purchase_resales" ("purchase_id");

-- Cached sum of net proceeds on the purchase (mirrors refunded_cents).
ALTER TABLE "purchases" ADD COLUMN "resale_proceeds_cents" bigint NOT NULL DEFAULT 0;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "purchases" DROP COLUMN "resale_proceeds_cents";
DROP TABLE IF EXISTS "purchase_resales";

-- +goose StatementEnd
