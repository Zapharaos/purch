-- +goose Up
-- +goose StatementBegin
-- Read access to the security audit trail (suspicious logins, per-user auth event
-- history, login-by-country stats).
insert into public.permissions ("value", description, scope)
values ('admin.audit.read', 'Read the security audit trail', 'admin')
ON CONFLICT (value) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM permissions WHERE "value" = 'admin.audit.read';
-- +goose StatementEnd
