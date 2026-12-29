-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Purchase refunds
--
-- Refunds are events recorded over time: several per purchase, possibly partial,
-- optionally scoped to a single item (item_id) or the whole purchase (item_id
-- NULL). purchases.refunded_cents becomes a CACHED sum of these rows, so the
-- refunded filter / Stats keep working unchanged.
--
-- item_id uses ON DELETE SET NULL (not CASCADE): refunds are financial history;
-- replacing a purchase's items must not erase them — they fall back to
-- purchase-level scope instead.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "purchase_refunds"
(
    "id"           uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "purchase_id"  uuid             NOT NULL,
    "user_id"      uuid             NOT NULL,
    "item_id"      uuid,  -- NULL = applies to the whole purchase
    "amount_cents" bigint           NOT NULL,
    "refunded_at"  date             NOT NULL DEFAULT CURRENT_DATE,
    "note"         varchar(200)     NOT NULL DEFAULT '',
    "position"     integer          NOT NULL DEFAULT 0,
    "created_at"   timestamptz      NOT NULL DEFAULT (NOW()),
    CONSTRAINT "purchase_refunds_amount_check" CHECK ("amount_cents" > 0)
);

ALTER TABLE "purchase_refunds"
    ADD FOREIGN KEY ("purchase_id") REFERENCES "purchases" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_refunds"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "purchase_refunds"
    ADD FOREIGN KEY ("item_id") REFERENCES "purchase_items" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_purchase_refunds_purchase" ON "purchase_refunds" ("purchase_id");

-- Backfill: turn every existing purchase-level refunded amount into a single
-- refund row, so refunded_cents == SUM(purchase_refunds) holds from the start.
INSERT INTO "purchase_refunds" ("purchase_id", "user_id", "amount_cents", "refunded_at")
SELECT "id", "user_id", "refunded_cents", COALESCE("refunded_at"::date, "purchased_at")
FROM "purchases"
WHERE "refunded_cents" > 0;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS "purchase_refunds";

-- +goose StatementEnd
