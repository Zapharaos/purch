-- +goose Up
-- +goose StatementBegin

-- A purchase whose items carry their own cashback gets the sum of those as its
-- cashback (items without one count for 0), as the API now keeps it.
UPDATE "purchases" p
SET "cashback_cents" = s.total
FROM (SELECT "purchase_id", SUM("cashback_cents") AS total
      FROM "purchase_items"
      WHERE "cashback_cents" IS NOT NULL
      GROUP BY "purchase_id") s
WHERE p."id" = s."purchase_id" AND p."cashback_cents" <> s.total;

-- +goose StatementEnd

-- +goose Down
-- Data fix only: the previous purchase-level amounts are not kept.
SELECT 1;
