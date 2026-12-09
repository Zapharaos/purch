-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- A subscription filed in a notebook can be a single line standing for the
-- subscription itself (name, amount, period, running monthly cost) WITHOUT
-- pulling the purchases it generated into the notebook totals.
--
-- include_charges = true keeps the former behaviour (the entry sums every
-- charge); existing entries keep it.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "notebook_entries"
    ADD COLUMN "include_charges" boolean NOT NULL DEFAULT true;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "notebook_entries" DROP COLUMN IF EXISTS "include_charges";

-- +goose StatementEnd
