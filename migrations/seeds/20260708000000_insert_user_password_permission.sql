-- +goose Up
-- +goose StatementBegin
insert into public.permissions ("value", description, scope)
values ('admin.users.password', 'Reset a user''s password', 'admin')
ON CONFLICT (value) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM permissions WHERE "value" = 'admin.users.password';
-- +goose StatementEnd
