-- +goose Up
-- A read-only token is only offered the MCP tools that change nothing.
ALTER TABLE "mcp_tokens" ADD COLUMN "read_only" boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE "mcp_tokens" DROP COLUMN "read_only";
