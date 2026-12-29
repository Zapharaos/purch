-- +goose Up
-- +goose StatementBegin

-- SSO accounts have no local password.
ALTER TABLE "users" ALTER COLUMN "password" DROP NOT NULL;

-- Links a user to an external OIDC identity (provider + subject).
CREATE TABLE "auth_identities"
(
    "id"         uuid PRIMARY KEY NOT NULL DEFAULT (gen_random_uuid()),
    "user_id"    uuid             NOT NULL,
    "provider"   varchar(64)      NOT NULL,
    "subject"    varchar(255)     NOT NULL,
    "email"      varchar(255),
    "created_at" timestamptz      NOT NULL DEFAULT (NOW()),
    UNIQUE ("provider", "subject")
);

ALTER TABLE "auth_identities"
    ADD FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;

CREATE INDEX "idx_auth_identities_user_id" ON "auth_identities" ("user_id");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS auth_identities;

-- Restore the NOT NULL constraint. Any password-less SSO users must be removed
-- first for this to succeed.
ALTER TABLE "users" ALTER COLUMN "password" SET NOT NULL;

-- +goose StatementEnd
