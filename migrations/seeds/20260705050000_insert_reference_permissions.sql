-- +goose Up
-- +goose StatementBegin
insert into public.permissions ("value", description, scope)
values ('admin.references.list', 'List shared references', 'admin'),
       ('admin.references.read', 'Read shared reference', 'admin'),
       ('admin.references.create', 'Create shared reference', 'admin'),
       ('admin.references.update', 'Update shared reference', 'admin'),
       ('admin.references.delete', 'Delete shared reference', 'admin')

ON CONFLICT (value) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM permissions WHERE "value" LIKE 'admin.references.%';
-- +goose StatementEnd
