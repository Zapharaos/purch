![Test](https://github.com/Zapharaos/purch/actions/workflows/ci.yml/badge.svg)

# Purch

Purch is a self-hosted purchase tracker for you and your household. It keeps what you buy, what it really cost you, and the
invoices and warranties that go with it, in one place. Your data stays on your server.

![The purchase list, with prices, statuses and totals](.github/assets/purchases.png)

<sub>Demo data.</sub>

## Features

- **Purchases**: items, shipping and discounts, cashback, refunds, resales, return deadlines and warranties, CSV and Excel import and export.
- **Subscriptions**: price changes over time, trials, reminders, and one purchase created for each charge.
- **Documents**: invoices and receipts with full-text search (OCR included). Optionally, Claude reads them and prepares the purchase.
- **Payments**: cards and accounts, instalments, and what people owe you.
- **Analytics**: spending by month, brand, shop or category, in your own currency.
- **Notebooks**: the running cost of a project, such as a PC you build or a bike you repair.
- **Wishlists**: private or shared by link, so guests can reserve a gift without an account.
- **Household**: see the purchases the others share with you.
- **AI agents**: an [MCP server](backend/docs/MCP.md) lets Claude and other clients read and write your purchases.
- **Security**: single sign-on (OpenID Connect), sessions, roles and permissions, sign-in audit.
- **Installable** on a phone (PWA), in English and French.

## Quick start (Docker)

Requirements: Docker with Compose v2.24 or later, and a reverse proxy with HTTPS in front of the app. While the repository is
private, so are its images: log in first with a GitHub token that has the `read:packages` scope
(`docker login ghcr.io -u <github-user>`).

```sh
git clone https://github.com/Zapharaos/purch.git
cd purch/deploy
cp .env.example .env && chmod 600 .env   # then fill in the secrets and the public URL
./deploy.sh <version>                    # a release tag, or sha-<commit>
```

The full guide (configuration, backups, upgrades, single sign-on) is in [deploy/README.md](deploy/README.md).

## Repository layout

| Folder | Content |
|---|---|
| [`backend/`](backend/README.md) | HTTP API and MCP server, one Go process, with its PostgreSQL migrations |
| [`ui/`](ui/README.md) | Angular web app |
| [`deploy/`](deploy/README.md) | Self-hosting with the prebuilt images: Docker Compose, deploy, backup and rollback script |

## Local development

Requires Docker, the Go version in `backend/go.mod`, and Node 24 or later.

```bash
# 1. Database
cd backend
cp .env.example .env
docker compose -f docker-compose.dev.yml up -d postgres

# 2. API on http://localhost:3000 (runs migrations and seeds on startup)
go run .

# 3. Web app on http://localhost:4200, in another terminal
cd ui
npm ci
npm start
```

The UI dev server proxies `/api` to port 3000. Sign in with `admin` / `admin` (`auth.superuser` in
`backend/config/config.yaml`).

```bash
cd backend && go vet ./... && go test ./...
cd ui && npm run build && npm test
```

Database tests are skipped unless `PURCH_TEST_DB_DSN` is set. Point it at a separate database, since the tests write to it,
and add `-p 1` when that database is empty. The browser tests are described in [ui/README.md](ui/README.md).

## API contract

`backend/docs/swagger.yaml` is generated from the Go handlers, and `ui/src/app/core/api` is generated from it.
See [CLAUDE.md](CLAUDE.md) for the steps.

## License

[MIT](LICENSE)
