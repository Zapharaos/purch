-- +goose Up
-- +goose StatementBegin

-- Accounts are looked up by email without the case. Which of two duplicates to keep is a decision
-- for the administrator: nothing is merged or deleted here.
DO
$$
    BEGIN
        IF EXISTS (SELECT 1 FROM users GROUP BY lower(email) HAVING COUNT(*) > 1) THEN
            RAISE EXCEPTION 'Some accounts have emails that only differ by the case. Change or delete the ones you do not keep, then start again. To list them: SELECT id, email, created_at FROM users WHERE lower(email) IN (SELECT lower(email) FROM users GROUP BY 1 HAVING COUNT(*) > 1) ORDER BY lower(email);';
        END IF;
    END
$$;

CREATE UNIQUE INDEX "users_email_lower_key" ON "users" (lower("email"));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS users_email_lower_key;

-- +goose StatementEnd
