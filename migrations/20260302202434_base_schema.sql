-- +goose Up
-- +goose StatementBegin
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- ─────────────────────────────────────────────────────────────────────────────
-- Users & RBAC
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "users"
(
    "id"                 uuid PRIMARY KEY    NOT NULL DEFAULT (gen_random_uuid()),
    "email"              varchar(100) UNIQUE NOT NULL,
    "password"           varchar(100)        NOT NULL,
    "first_name"         varchar(100)        NOT NULL,
    "last_name"          varchar(100)        NOT NULL,
    "date_of_birth"      date,
    "terms_id"           uuid,
    "terms_accepted_at"  timestamptz,
    "limited_at"         timestamptz,
    "locked_until"       timestamptz,
    "last_activity_at"   timestamptz,
    "last_login_country" varchar(2),
    "updated_at"         timestamptz         NOT NULL,
    "created_at"         timestamptz         NOT NULL DEFAULT (NOW())
);

CREATE TABLE "permissions"
(
    "id"          uuid PRIMARY KEY    NOT NULL DEFAULT (gen_random_uuid()),
    "value"       varchar(100) UNIQUE NOT NULL,
    "description" varchar(256)        NOT NULL,
    "scope"       VARCHAR(255)        NOT NULL DEFAULT 'admin'
);

CREATE TABLE "roles"
(
    "id"                  uuid PRIMARY KEY    NOT NULL DEFAULT (gen_random_uuid()),
    "name"                varchar(100) UNIQUE NOT NULL,
    "is_added_by_default" BOOLEAN             NOT NULL DEFAULT FALSE
);

CREATE TABLE "user_roles"
(
    "user_id" uuid NOT NULL,
    "role_id" uuid NOT NULL,
    PRIMARY KEY ("user_id", "role_id")
);

CREATE TABLE "role_permissions"
(
    "role_id"       uuid NOT NULL,
    "permission_id" uuid NOT NULL,
    PRIMARY KEY ("role_id", "permission_id")
);

ALTER TABLE "user_roles"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "user_roles"
    ADD FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON DELETE CASCADE;
ALTER TABLE "role_permissions"
    ADD FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON DELETE CASCADE;
ALTER TABLE "role_permissions"
    ADD FOREIGN KEY ("permission_id") REFERENCES "permissions" ("id") ON DELETE CASCADE;

-- ─────────────────────────────────────────────────────────────────────────────
-- Per-device JWT sessions
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "user_sessions"
(
    "jti"          uuid PRIMARY KEY NOT NULL,
    "user_id"      uuid,
    "ip_raw"       varchar(64),
    "ip_hash"      varchar(128),
    "country_code" varchar(2),
    "user_agent"   text,
    "created_at"   timestamptz      NOT NULL DEFAULT (NOW()),
    "last_seen_at" timestamptz      NOT NULL DEFAULT (NOW()),
    "revoked_at"   timestamptz,
    "expires_at"   timestamptz      NOT NULL
);

ALTER TABLE "user_sessions"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_user_sessions_user_id" ON "user_sessions" ("user_id");

-- ─────────────────────────────────────────────────────────────────────────────
-- Authentication audit events
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "auth_events"
(
    "id"           uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"      uuid,
    "email_hash"   varchar(128)     NOT NULL,
    "event_type"   varchar(40)      NOT NULL,
    "ip_raw"       varchar(64),
    "ip_hash"      varchar(128),
    "user_agent"   text,
    "country_code" varchar(2),
    "occurred_at"  timestamptz      NOT NULL DEFAULT (NOW()),
    "expires_at"   timestamptz
);

ALTER TABLE "auth_events"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_auth_events_user_id" ON "auth_events" ("user_id");
CREATE INDEX "idx_auth_events_occurred_at" ON "auth_events" ("occurred_at");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS auth_events;
DROP TABLE IF EXISTS user_sessions;
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS user_roles;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS users;
DROP EXTENSION IF EXISTS pgcrypto;
-- +goose StatementEnd
