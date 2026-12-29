# CLAUDE.md

Purch is a self-hosted purchase tracker. It is a monolith: one backend process, no microservices.

| Folder | Content | Run commands from |
|---|---|---|
| `backend/` | Go API + MCP server, PostgreSQL migrations | `backend/` (`go ...`, `make ...`) |
| `ui/` | Angular 21 app | `ui/` (`npm ...`) |
| `deploy/` | Self-hosting with the prebuilt GHCR images (`compose.yml`, `deploy.sh`) | `deploy/` |
| `.github/` | `ci.yml` (tests), `build.yml` (image builds of the PRs), `release.yml` (published images), Dependabot | n/a |

Read `ui/CLAUDE.md` before changing the UI.

## Rules

- **English only** in code, comments, commit messages and docs. French exists only as a translation.
- **UI strings in English and French:** every one goes in both `ui/src/assets/i18n/en.json` and `fr.json`.
- **Self-hosting changes** (new required secret, env var or service) also update `deploy/compose.yml`,
  `deploy/.env.example` and `deploy/README.md`. `deploy/` follows the same method as the flav and fihub repositories.

## Commands

```bash
# backend/
docker compose -f docker-compose.dev.yml up -d postgres   # host port 5435, needs backend/.env (copy .env.example)
go run .                                                  # :3000
go build ./... && go vet ./... && gofmt -l . && go test ./...

# ui/
npm start         # :4200, proxies /api to :3000
npm run build     # the UI check
npm test          # server.mjs (production server: /api proxy, headers), after a build
npm run e2e       # Playwright (e2e/): main flows on the real backend, after a build
```

`npm run e2e` starts the backend and the built UI itself, on ports 3100 and 4100. Once, before the first run:
`npx playwright install chromium` in `ui/`, and
`docker compose -f docker-compose.dev.yml exec postgres createdb -U postgres purch_e2e` in `backend/`.

DB integration tests need `PURCH_TEST_DB_DSN`. Use a separate database, not `purch`,
and `-p 1` if it is empty (packages race to migrate it).

## Changing the API

Change both sides together:

1. Edit the handler/DTO, then run `swag init -ot yaml` in `backend/`.
2. Regenerate `ui/src/app/core/api` from `backend/docs/swagger.yaml` with
   openapi-generator (`make swagger-gen` in `backend/`, needs Docker). Never hand-edit that folder.
3. Run `npm run build` in `ui/`.
