-- +goose Up
-- +goose StatementBegin

-- ─────────────────────────────────────────────────────────────────────────────
-- MCP tokens (API keys for the Model Context Protocol endpoint)
--
-- Long-lived personal access tokens used to authenticate MCP clients. Only the
-- keyed hash (HMAC-SHA256 with mcp.token_secret) is stored — never the plaintext.
-- ─────────────────────────────────────────────────────────────────────────────

CREATE TABLE "mcp_tokens"
(
    "id"           uuid PRIMARY KEY     NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"      uuid                 NOT NULL,
    "name"         varchar(120)         NOT NULL,
    "token_hash"   varchar(128) UNIQUE  NOT NULL,
    "created_at"   timestamptz          NOT NULL DEFAULT (NOW()),
    "expires_at"   timestamptz,
    "last_used_at" timestamptz,
    "revoked_at"   timestamptz
);

ALTER TABLE "mcp_tokens"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_mcp_tokens_user_id" ON "mcp_tokens" ("user_id");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS mcp_tokens;

-- +goose StatementEnd
