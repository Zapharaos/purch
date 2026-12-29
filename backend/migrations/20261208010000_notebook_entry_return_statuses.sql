-- +goose Up
-- +goose StatementBegin

-- Notebook entries can also be marked returned to the seller or refunded.
ALTER TABLE "notebook_entries" DROP CONSTRAINT "chk_notebook_entries_status";
ALTER TABLE "notebook_entries" ADD CONSTRAINT "chk_notebook_entries_status"
    CHECK ("status" IN ('in_use', 'replaced', 'sold', 'lost', 'returned', 'refunded'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

UPDATE "notebook_entries" SET "status" = 'lost' WHERE "status" IN ('returned', 'refunded');
ALTER TABLE "notebook_entries" DROP CONSTRAINT "chk_notebook_entries_status";
ALTER TABLE "notebook_entries" ADD CONSTRAINT "chk_notebook_entries_status"
    CHECK ("status" IN ('in_use', 'replaced', 'sold', 'lost'));

-- +goose StatementEnd
