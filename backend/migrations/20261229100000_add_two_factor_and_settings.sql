-- +goose Up
-- +goose StatementBegin

-- TOTP configuration of a user: pending until enabled_at is set. The secret is encrypted
-- (AES-256-GCM, nonce first), last_used_step rejects the reuse of a code.
CREATE TABLE "user_two_factor"
(
    "user_id"        uuid PRIMARY KEY NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "secret"         bytea            NOT NULL,
    "last_used_step" bigint           NOT NULL DEFAULT 0,
    "created_at"     timestamptz      NOT NULL DEFAULT (NOW()),
    "enabled_at"     timestamptz
);

-- Single-use recovery codes, hashed.
CREATE TABLE "user_recovery_codes"
(
    "user_id"    uuid        NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "code_hash"  varchar(64) NOT NULL,
    "created_at" timestamptz NOT NULL DEFAULT (NOW()),
    "used_at"    timestamptz,
    PRIMARY KEY ("user_id", "code_hash")
);

-- Settings changed by the administrators at runtime (secrets inside a value are encrypted).
CREATE TABLE "app_settings"
(
    "key"        varchar(64) PRIMARY KEY NOT NULL,
    "value"      jsonb                   NOT NULL,
    "updated_at" timestamptz             NOT NULL DEFAULT (NOW())
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS app_settings;
DROP TABLE IF EXISTS user_recovery_codes;
DROP TABLE IF EXISTS user_two_factor;
-- +goose StatementEnd
