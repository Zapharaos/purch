-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Wishlists v2: customisation (cover, theme, budget, event date), sections with
-- an image, item images, tags, link previews, quantities / group gifts, and the
-- link with purchases.
--
-- Reservations become contributions: an item wanted in several copies can be
-- reserved in parts, a group gift collects any number of contributors. The
-- owner only sees them when show_reservations is on (surprise mode off).
-- Images are stored blobs (storage key + sniffed MIME), never remote URLs: the
-- CSP only allows same-origin images.
-- ─────────────────────────────────────────────────────────────────────────────

ALTER TABLE "wishlists"
    ADD COLUMN "cover_key"         text,
    ADD COLUMN "cover_mime"        text,
    ADD COLUMN "theme_color"       varchar(7)  NOT NULL DEFAULT '',
    ADD COLUMN "budget_cents"      bigint,
    ADD COLUMN "currency"          varchar(3)  NOT NULL DEFAULT 'EUR',
    ADD COLUMN "event_date"        date,
    ADD COLUMN "archived_at"       timestamptz,
    ADD COLUMN "show_reservations" boolean     NOT NULL DEFAULT false,
    ADD CONSTRAINT "chk_wishlists_budget" CHECK ("budget_cents" IS NULL OR "budget_cents" >= 0);

CREATE TABLE "wishlist_sections" (
    "id"          uuid        NOT NULL,
    "wishlist_id" uuid        NOT NULL REFERENCES "wishlists" ("id") ON DELETE CASCADE,
    "title"       text        NOT NULL,
    "description" text        NOT NULL DEFAULT '',
    "image_key"   text,
    "image_mime"  text,
    "position"    integer     NOT NULL DEFAULT 0,
    "created_at"  timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("id")
);
CREATE INDEX "idx_wishlist_sections_wishlist" ON "wishlist_sections" ("wishlist_id");

ALTER TABLE "wishlist_items"
    ADD COLUMN "section_id"  uuid REFERENCES "wishlist_sections" ("id") ON DELETE SET NULL,
    ADD COLUMN "image_key"   text,
    ADD COLUMN "image_mime"  text,
    ADD COLUMN "quantity"    integer NOT NULL DEFAULT 1,
    ADD COLUMN "group_gift"  boolean NOT NULL DEFAULT false,
    ADD COLUMN "tags"        text[]  NOT NULL DEFAULT '{}',
    ADD COLUMN "link_title"  text    NOT NULL DEFAULT '',
    ADD COLUMN "link_site"   text    NOT NULL DEFAULT '',
    ADD COLUMN "purchase_id" uuid REFERENCES "purchases" ("id") ON DELETE SET NULL,
    ADD CONSTRAINT "chk_wishlist_items_quantity" CHECK ("quantity" BETWEEN 1 AND 999);
CREATE INDEX "idx_wishlist_items_tags" ON "wishlist_items" USING GIN ("tags");

-- Reservations → contributions (several per item).
ALTER TABLE "wishlist_reservations" DROP CONSTRAINT "wishlist_reservations_pkey";
ALTER TABLE "wishlist_reservations"
    ADD COLUMN "id"       uuid    NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN "quantity" integer NOT NULL DEFAULT 1,
    ADD COLUMN "message"  text    NOT NULL DEFAULT '',
    ADD PRIMARY KEY ("id"),
    ADD CONSTRAINT "chk_wishlist_reservations_quantity" CHECK ("quantity" >= 1);
ALTER TABLE "wishlist_reservations" ALTER COLUMN "id" DROP DEFAULT;
CREATE INDEX "idx_wishlist_reservations_item" ON "wishlist_reservations" ("item_id");
CREATE UNIQUE INDEX "uq_wishlist_reservations_release" ON "wishlist_reservations" ("release_token");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS "uq_wishlist_reservations_release";
DROP INDEX IF EXISTS "idx_wishlist_reservations_item";
-- Keep one contribution per item so the original primary key can come back.
DELETE FROM "wishlist_reservations" r USING "wishlist_reservations" o
    WHERE r.item_id = o.item_id AND r.created_at > o.created_at;
ALTER TABLE "wishlist_reservations" DROP CONSTRAINT "wishlist_reservations_pkey";
ALTER TABLE "wishlist_reservations"
    DROP CONSTRAINT IF EXISTS "chk_wishlist_reservations_quantity",
    DROP COLUMN "id", DROP COLUMN "quantity", DROP COLUMN "message",
    ADD PRIMARY KEY ("item_id");

DROP INDEX IF EXISTS "idx_wishlist_items_tags";
ALTER TABLE "wishlist_items"
    DROP CONSTRAINT IF EXISTS "chk_wishlist_items_quantity",
    DROP COLUMN "section_id", DROP COLUMN "image_key", DROP COLUMN "image_mime",
    DROP COLUMN "quantity", DROP COLUMN "group_gift", DROP COLUMN "tags",
    DROP COLUMN "link_title", DROP COLUMN "link_site", DROP COLUMN "purchase_id";

DROP TABLE IF EXISTS "wishlist_sections";

ALTER TABLE "wishlists"
    DROP CONSTRAINT IF EXISTS "chk_wishlists_budget",
    DROP COLUMN "cover_key", DROP COLUMN "cover_mime", DROP COLUMN "theme_color",
    DROP COLUMN "budget_cents", DROP COLUMN "currency", DROP COLUMN "event_date",
    DROP COLUMN "archived_at", DROP COLUMN "show_reservations";

-- +goose StatementEnd
