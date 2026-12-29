-- +goose Up
-- +goose StatementBegin
-- Runtime settings (single sign-on). super_admin has them through its wildcard.
insert into public.permissions ("value", description, scope)
values ('admin.settings.read', 'Read the application settings', 'admin'),
       ('admin.settings.update', 'Update the application settings', 'admin')
ON CONFLICT (value) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM permissions WHERE "value" IN ('admin.settings.read', 'admin.settings.update');
-- +goose StatementEnd
