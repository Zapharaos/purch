-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- Wishlists: user-owned lists of things not bought yet. Private by default; a
-- public wishlist is readable by anyone holding its share link (share_token),
-- without an account. Visitors may reserve an item (gift-list style); the owner
-- never sees reservations. The token survives going back to private so the link
-- works again once re-published; regenerating it invalidates old links.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "wishlists" (
    "id"          uuid        NOT NULL,
    "user_id"     uuid        NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "name"        text        NOT NULL,
    "description" text        NOT NULL DEFAULT '',
    "visibility"  varchar(8)  NOT NULL DEFAULT 'private',
    "share_token" text,
    "updated_at"  timestamptz NOT NULL DEFAULT (NOW()),
    "created_at"  timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("id"),
    CONSTRAINT "chk_wishlists_visibility" CHECK ("visibility" IN ('private', 'public'))
);
CREATE INDEX "idx_wishlists_user" ON "wishlists" ("user_id");
CREATE UNIQUE INDEX "uq_wishlists_share_token" ON "wishlists" ("share_token") WHERE "share_token" IS NOT NULL;

CREATE TABLE "wishlist_items" (
    "id"           uuid        NOT NULL,
    "wishlist_id"  uuid        NOT NULL REFERENCES "wishlists" ("id") ON DELETE CASCADE,
    "label"        text        NOT NULL,
    "link"         text        NOT NULL DEFAULT '',
    "note"         text        NOT NULL DEFAULT '',
    "price_cents"  bigint,
    "currency"     varchar(3)  NOT NULL DEFAULT 'EUR',
    "priority"     smallint    NOT NULL DEFAULT 1,
    "position"     integer     NOT NULL DEFAULT 0,
    "purchased_at" timestamptz,
    "created_at"   timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("id"),
    CONSTRAINT "chk_wishlist_items_priority" CHECK ("priority" BETWEEN 0 AND 2),
    CONSTRAINT "chk_wishlist_items_price" CHECK ("price_cents" IS NULL OR "price_cents" >= 0)
);
CREATE INDEX "idx_wishlist_items_wishlist" ON "wishlist_items" ("wishlist_id");

CREATE TABLE "wishlist_reservations" (
    "item_id"       uuid        NOT NULL REFERENCES "wishlist_items" ("id") ON DELETE CASCADE,
    "reserver_name" text        NOT NULL DEFAULT '',
    "release_token" text        NOT NULL,
    "created_at"    timestamptz NOT NULL DEFAULT (NOW()),
    PRIMARY KEY ("item_id")
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS "wishlist_reservations";
DROP TABLE IF EXISTS "wishlist_items";
DROP TABLE IF EXISTS "wishlists";

-- +goose StatementEnd
