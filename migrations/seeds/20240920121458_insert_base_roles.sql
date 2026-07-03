-- +goose Up
-- +goose StatementBegin

insert into roles (id, name)
values ('c01878e9-a91c-432b-963e-f1948d7b0ca6', 'super_admin')
on conflict (name) do nothing;

insert into role_permissions (role_id, permission_id)
select 'c01878e9-a91c-432b-963e-f1948d7b0ca6', id from permissions where value = '*'
on conflict (role_id, permission_id) do nothing;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
delete from role_permissions where role_id = 'c01878e9-a91c-432b-963e-f1948d7b0ca6';
delete from roles where id = 'c01878e9-a91c-432b-963e-f1948d7b0ca6';
-- +goose StatementEnd
