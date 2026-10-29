-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Households (shared purchase supervision), ported from flav's family groups.
--
-- A household is a named set of users. A user may belong to several households
-- and appears at most once in each. Roles: owner (creator, immutable), admin
-- (manages members and invitations), member.
--
-- Sharing is per purchase: one purchase_household_shares row per (purchase,
-- household) grant; no row = not shared. Household members get READ access to
-- shared purchases (details, items, documents); only the owner edits. A member's
-- share_new_purchases flag auto-grants every purchase they create afterwards
-- (form, import, subscriptions, MCP…) through a trigger.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "households" (
    "id"         uuid        NOT NULL,
    "name"       text        NOT NULL,
    "updated_at" timestamptz NOT NULL,
    "created_at" timestamptz NOT NULL,
    PRIMARY KEY ("id")
);

CREATE TABLE "household_members" (
    "id"                  uuid        NOT NULL,
    "household_id"        uuid        NOT NULL REFERENCES "households" ("id") ON DELETE CASCADE,
    "user_id"             uuid        NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "role"                text        NOT NULL DEFAULT 'member',
    "share_new_purchases" boolean     NOT NULL DEFAULT true,
    "invited_by_id"       uuid        REFERENCES "users" ("id") ON DELETE SET NULL,
    "joined_at"           timestamptz NOT NULL DEFAULT (NOW()),
    "created_at"          timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("id"),
    CONSTRAINT "chk_household_members_role" CHECK (role IN ('owner', 'admin', 'member'))
);

CREATE UNIQUE INDEX "uq_household_members_household_user" ON "household_members" ("household_id", "user_id");
CREATE INDEX "idx_household_members_user" ON "household_members" ("user_id");

CREATE TABLE "household_invitations" (
    "id"              uuid        NOT NULL,
    "household_id"    uuid        NOT NULL REFERENCES "households" ("id") ON DELETE CASCADE,
    "invited_by_id"   uuid        REFERENCES "users" ("id") ON DELETE SET NULL,
    "invited_user_id" uuid        NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "accepted_at"     timestamptz,
    "declined_at"     timestamptz,
    "expires_at"      timestamptz NOT NULL,
    "created_at"      timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("id")
);

-- Only a still-pending invitation blocks a new one (a user who left can be re-invited).
CREATE UNIQUE INDEX "uq_household_invitations_pending"
    ON "household_invitations" ("household_id", "invited_user_id")
    WHERE "accepted_at" IS NULL AND "declined_at" IS NULL;
CREATE INDEX "idx_household_invitations_user" ON "household_invitations" ("invited_user_id");

CREATE TABLE "purchase_household_shares" (
    "purchase_id"  uuid        NOT NULL REFERENCES "purchases" ("id") ON DELETE CASCADE,
    "household_id" uuid        NOT NULL REFERENCES "households" ("id") ON DELETE CASCADE,
    "created_at"   timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("purchase_id", "household_id")
);
CREATE INDEX "idx_purchase_household_shares_household" ON "purchase_household_shares" ("household_id");

-- Auto-share new purchases with the households whose member opted in.
CREATE FUNCTION "share_new_purchase_with_households"() RETURNS trigger AS $$
BEGIN
    INSERT INTO purchase_household_shares (purchase_id, household_id)
    SELECT NEW.id, m.household_id
    FROM household_members m
    WHERE m.user_id = NEW.user_id AND m.share_new_purchases
    ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER "trg_purchases_share_with_households"
    AFTER INSERT ON "purchases"
    FOR EACH ROW EXECUTE FUNCTION "share_new_purchase_with_households"();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TRIGGER IF EXISTS "trg_purchases_share_with_households" ON "purchases";
DROP FUNCTION IF EXISTS "share_new_purchase_with_households"();
DROP TABLE IF EXISTS "purchase_household_shares";
DROP TABLE IF EXISTS "household_invitations";
DROP TABLE IF EXISTS "household_members";
DROP TABLE IF EXISTS "households";

-- +goose StatementEnd
