-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Notebooks: user-scoped "mini ledgers" grouping purchases around one project
-- (a self-built PC, a bike, a renovation…). Independent from the single category
-- and the global tags: a purchase can belong to several notebooks and always stays
-- in the global purchase list.
--
-- A notebook has its own sections (its private "tags": CPU, GPU, RAM…), so two
-- notebooks never share or pollute each other's labels.
--
-- An entry links a notebook to either a WHOLE purchase (item_id NULL) or a single
-- item of it (item_id set), optionally filed under a section. For one notebook a
-- purchase is linked either whole or item by item, never both (enforced by the
-- repository; the partial unique indexes below forbid exact duplicates).
-- Item links cascade when the item is removed from the purchase.
--
-- An entry's status tells whether the part is still in use (current build) or
-- belongs to the project's history: replaced, sold/given away, or lost/broken.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "notebooks" (
    "id"           uuid        NOT NULL,
    "user_id"      uuid        NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "name"         text        NOT NULL,
    "description"  text        NOT NULL DEFAULT '',
    "color"        varchar(7)  NOT NULL DEFAULT '',
    "icon"         varchar(40) NOT NULL DEFAULT '',
    "budget_cents" bigint,
    "currency"     varchar(3)  NOT NULL DEFAULT 'EUR',
    "archived_at"  timestamptz,
    "updated_at"   timestamptz NOT NULL,
    "created_at"   timestamptz NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "chk_notebooks_budget" CHECK ("budget_cents" IS NULL OR "budget_cents" >= 0)
);
CREATE INDEX "idx_notebooks_user" ON "notebooks" ("user_id");

CREATE TABLE "notebook_sections" (
    "id"          uuid        NOT NULL,
    "notebook_id" uuid        NOT NULL REFERENCES "notebooks" ("id") ON DELETE CASCADE,
    "name"        text        NOT NULL,
    "color"       varchar(7)  NOT NULL DEFAULT '',
    "position"    integer     NOT NULL DEFAULT 0,
    "created_at"  timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("id")
);
CREATE INDEX "idx_notebook_sections_notebook" ON "notebook_sections" ("notebook_id");
CREATE UNIQUE INDEX "uq_notebook_sections_name" ON "notebook_sections" ("notebook_id", LOWER("name"));

CREATE TABLE "notebook_entries" (
    "id"          uuid        NOT NULL,
    "notebook_id" uuid        NOT NULL REFERENCES "notebooks" ("id") ON DELETE CASCADE,
    "purchase_id" uuid        NOT NULL REFERENCES "purchases" ("id") ON DELETE CASCADE,
    "item_id"     uuid        REFERENCES "purchase_items" ("id") ON DELETE CASCADE,
    "section_id"  uuid        REFERENCES "notebook_sections" ("id") ON DELETE SET NULL,
    "note"        text        NOT NULL DEFAULT '',
    "status"      varchar(16) NOT NULL DEFAULT 'in_use',
    "position"    integer     NOT NULL DEFAULT 0,
    "created_at"  timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("id"),
    CONSTRAINT "chk_notebook_entries_status" CHECK ("status" IN ('in_use', 'replaced', 'sold', 'lost'))
);
CREATE INDEX "idx_notebook_entries_notebook" ON "notebook_entries" ("notebook_id");
CREATE INDEX "idx_notebook_entries_purchase" ON "notebook_entries" ("purchase_id");
CREATE UNIQUE INDEX "uq_notebook_entries_whole"
    ON "notebook_entries" ("notebook_id", "purchase_id") WHERE "item_id" IS NULL;
CREATE UNIQUE INDEX "uq_notebook_entries_item"
    ON "notebook_entries" ("notebook_id", "item_id") WHERE "item_id" IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS "notebook_entries";
DROP TABLE IF EXISTS "notebook_sections";
DROP TABLE IF EXISTS "notebooks";

-- +goose StatementEnd
