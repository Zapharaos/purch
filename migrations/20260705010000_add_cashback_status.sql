-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Cashback status
--
-- Tracks the cashback lifecycle of a purchase independently of its main workflow
-- status (a purchase can be received while its cashback is still pending).
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "purchases"
    ADD COLUMN "cashback_status" varchar(16) NOT NULL DEFAULT 'none';

ALTER TABLE "purchases"
    ADD CONSTRAINT "purchases_cashback_status_check"
        CHECK ("cashback_status" IN ('none', 'expected', 'waiting', 'paid', 'rejected'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE "purchases" DROP CONSTRAINT IF EXISTS "purchases_cashback_status_check";
ALTER TABLE "purchases" DROP COLUMN IF EXISTS "cashback_status";

-- +goose StatementEnd
