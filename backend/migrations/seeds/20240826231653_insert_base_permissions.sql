-- +goose Up
-- +goose StatementBegin
insert into public.permissions ("value", description, scope)
values ('*', 'All permissions', 'all'),
       --
       ('admin.users.list', 'List users', 'admin'),
       ('admin.users.read', 'Read user', 'admin'),
       ('admin.users.update', 'Update user', 'admin'),
       ('admin.users.delete', 'Delete user', 'admin'),
       ('admin.users.roles.list', 'List a user''s roles', 'admin'),
       ('admin.users.roles.update', 'Update a user''s roles', 'admin'),
       ('users.search', 'Search users', 'admin'),
       --
       ('admin.roles.list', 'List roles', 'admin'),
       ('admin.roles.create', 'Create role', 'admin'),
       ('admin.roles.update', 'Update role', 'admin'),
       ('admin.roles.delete', 'Delete role', 'admin'),
       ('admin.roles.read', 'Read role', 'admin'),
       ('admin.roles.permissions.list', 'List a role''s permissions', 'admin'),
       ('admin.roles.permissions.update', 'Update a role''s permissions', 'admin'),
       ('admin.roles.users.list', 'List users in a role', 'admin'),
       ('admin.roles.users.update', 'Update users in a role', 'admin'),
       ('admin.roles.users.delete', 'Remove a user from a role', 'admin'),
       --
       ('admin.permissions.list', 'List permissions', 'admin'),
       ('admin.permissions.create', 'Create permission', 'admin'),
       ('admin.permissions.update', 'Update permission', 'admin'),
       ('admin.permissions.delete', 'Delete permission', 'admin'),
       ('admin.permissions.read', 'Read permission', 'admin')

ON CONFLICT (value) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM permissions WHERE "value" != '*';
-- +goose StatementEnd
