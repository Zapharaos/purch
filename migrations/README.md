Install goose

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest
```

Create a new migration

```bash
goose create create_users_table sql
```

Apply the migration

```bash
# Powershell
goose -dir migrations postgres "host=localhost port=5432 user=postgres password=postgres dbname=zensus sslmode=disable" up

# Bash
GOOSE_DRIVER=postgres GOOSE_DBSTRING="user=postgres dbname=postgres password=postgres host=localhost sslmode=disable" goose up
```