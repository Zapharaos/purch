Use `-no-versioning` flag to prevent the seed from being versioned. This is useful for seeds that are not meant to be
run multiple times, such as a seed that creates a user account for the application owner.

```bash
goose up -no-versioning
```

With connection string:

```bash
GOOSE_DRIVER=postgres GOOSE_DBSTRING="user=postgres dbname=postgres password=postgres host=localhost sslmode=disable" goose up -no-versioning
```

Powershell command to list all permissions in this project:
```powershell
Select-String -Pattern "<b>(.*?)</b>" -Path "internal\handlers\*.go" | ForEach-Object { $_.Matches.Groups[1].Value } | Sort-Object | Get-Unique
```