-- +goose Up
-- What AI assistants change for a user: which tool, on what, with which token and whether it
-- worked. Never what was sent. Deleted after one year by the janitor.
CREATE TABLE "mcp_token_actions" (
  "id" bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  "token_id" uuid NOT NULL REFERENCES "mcp_tokens" ("id") ON DELETE CASCADE,
  "tool" varchar(64) NOT NULL,
  "resource_id" uuid,
  "failed" boolean NOT NULL DEFAULT false,
  "occurred_at" timestamptz NOT NULL DEFAULT NOW()
);
CREATE INDEX "idx_mcp_token_actions_token" ON "mcp_token_actions" ("token_id", "occurred_at" DESC);
CREATE INDEX "idx_mcp_token_actions_occurred_at" ON "mcp_token_actions" ("occurred_at");

-- +goose Down
DROP TABLE "mcp_token_actions";
