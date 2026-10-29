# Deploying Purch

```
push to main (purch-backend or purch-ui)
  → GitHub Actions: tests, Docker image published on registry.schawnndev.fr (tags latest and sha-<commit>; a v* tag publishes :<version>)
  → signed call to the Komodo webhook
  → Komodo pulls the new images and restarts the stack
```

The stack ([`compose.yaml`](compose.yaml)) serves https://purch.freits.fr (`PURCH_DOMAIN`) with three containers:

- **postgres**: the database, in `/home/dev/matthieu/purch/postgres`, on the stack's private network only.
- **backend**: the API. Attachments (invoices, avatars, logos, document drafts) in
  `/home/dev/matthieu/purch/data`, logs in `/home/dev/matthieu/purch/logs`. Migrations run when it starts.
- **frontend**: the app (installable, with its service worker), which also forwards `/api` to the backend.
  It is the only one on the `proxy` network of
  [caddy-docker-proxy](https://github.com/lucaslorentz/caddy-docker-proxy), whose `caddy.*` labels give
  Caddy the domain, the certificate (Cloudflare DNS challenge with `CF_TOKEN_FREITS`) and the upstream.
  No port is published.

In production the backend refuses to start with a default or weak secret, superuser password or
database password, and lists the offending settings in its log.

## 1. Secrets

Generate them once, on your computer or the server:

```bash
openssl rand -base64 32 | tr -d '/+=' | cut -c1-32
```

for `PURCH_POSTGRES_PASSWORD` (letters and digits only, so it never needs quoting), and

```bash
openssl rand -base64 64 | tr -d '\n'; echo
```

twice, once for `PURCH_JWT_SIGNING_KEY` and once for `PURCH_MCP_TOKEN_SECRET` (each at least 32
characters). Choose `PURCH_SUPERUSER_PASSWORD` yourself (at least 12 characters) or generate one:

```bash
openssl rand -base64 18
```

In Komodo, **Settings → Variables**, add each one with **Secret** ticked:

| Komodo variable | Required | What |
|---|---|---|
| `PURCH_POSTGRES_PASSWORD` | yes | password of the `purch` database user |
| `PURCH_JWT_SIGNING_KEY` | yes | signs the login tokens |
| `PURCH_MCP_TOKEN_SECRET` | yes | hashes the MCP tokens |
| `PURCH_SUPERUSER_PASSWORD` | yes | password of the administrator account created on first start |
| `PURCH_ANTHROPIC_API_KEY` | no | automatic reading of invoices (console.anthropic.com → API keys) |
| `PURCH_MAIL_INBOX_IMAP_PASSWORD` | no | password of the mailbox receiving forwarded e-mails |

**Keep them.** Changing `PURCH_JWT_SIGNING_KEY` signs everyone out; changing `PURCH_MCP_TOKEN_SECRET`
invalidates every MCP token; `PURCH_POSTGRES_PASSWORD` is written into the database on its first start
and changing it afterwards needs an `ALTER USER` (see *Changing the database password*).

## 2. The Komodo stack

- **Name**: `purch` (the compose project name: containers are `purch-postgres-1`, `purch-backend-1`…,
  which the commands below and the backup script rely on).
- **Source**: Git repo `Zapharaos/purch-backend`, branch `main`, run directory `deploy`, file `compose.yaml`.
- **Registry**: the Komodo account of `registry.schawnndev.fr`.
- **Environment** (copy [`.env.example`](.env.example) and adapt):

  ```
  BACK_TAG=latest
  FRONT_TAG=latest
  PURCH_DOMAIN=purch.freits.fr
  POSTGRES_PASSWORD=[[PURCH_POSTGRES_PASSWORD]]
  JWT_SIGNING_KEY=[[PURCH_JWT_SIGNING_KEY]]
  MCP_TOKEN_SECRET=[[PURCH_MCP_TOKEN_SECRET]]
  SUPERUSER_EMAIL=you@example.com
  SUPERUSER_PASSWORD=[[PURCH_SUPERUSER_PASSWORD]]
  REGISTRATION_ENABLED=false
  ANTHROPIC_API_KEY=[[PURCH_ANTHROPIC_API_KEY]]
  ```

  `[[NAME]]` is replaced by the Komodo variable when the stack is deployed. Leave out the
  `ANTHROPIC_API_KEY` line if you have no key: documents are then kept and filled in by hand.

The DNS record of `purch.freits.fr` must point to the server in Cloudflare. Caddy picks the site up from
the labels once the stack runs.

Before the first deployment, create the folders on the server:

```bash
ssh dev@server mkdir -p /home/dev/matthieu/purch/postgres /home/dev/matthieu/purch/data /home/dev/matthieu/purch/logs
```

Then deploy the stack. On first start the backend creates the database tables, the base roles and the
administrator account `SUPERUSER_EMAIL` / `PURCH_SUPERUSER_PASSWORD`; sign in with it at
https://purch.freits.fr.

### Accounts

Sign-up is closed (`REGISTRATION_ENABLED=false`): an open sign-up page on a public server lets anyone
use the instance and its paid AI reading. To let someone create an account (e.g. to join your
household), set `REGISTRATION_ENABLED=true`, redeploy, let them sign up, then set it back to `false`.

### Optional features

- **Forwarded e-mails**: a dedicated mailbox whose provider delivers `factures+anything@…` to
  `factures@…` (sub-addressing) or a catch-all. Add to the environment:

  ```
  MAIL_INBOX_ENABLED=true
  MAIL_INBOX_ADDRESS=factures+{token}@example.com
  MAIL_INBOX_IMAP_HOST=imap.example.com
  MAIL_INBOX_IMAP_PORT=993
  MAIL_INBOX_IMAP_USERNAME=factures@example.com
  MAIL_INBOX_IMAP_PASSWORD=[[PURCH_MAIL_INBOX_IMAP_PASSWORD]]
  ```

  Details in [docs/DOCUMENTS.md](../docs/DOCUMENTS.md).
- **Sign-in countries** (security audit, unusual-country alerts): put a GeoLite2 country database at
  `/home/dev/matthieu/purch/data/geoip/ip-to-country.mmdb` and restart the backend. Without it the
  feature is simply off.

## 3. Deploying on every push

In the stack's **Config → Webhooks**, copy the **deploy** URL
(`https://<komodo>/listener/github/stack/<id>/deploy`). Then set the GitHub Actions secrets of **both**
repositories (`gh` CLI, or **Settings → Secrets and variables → Actions**):

```bash
for repo in Zapharaos/purch-backend Zapharaos/purch-ui; do
  gh secret set REGISTRY_USER -R "$repo"
  gh secret set REGISTRY_PASSWORD -R "$repo"
  gh secret set KOMODO_WEBHOOK_URL -R "$repo"
  gh secret set KOMODO_WEBHOOK_SECRET -R "$repo"
done
```

Each command prompts for the value:

- `REGISTRY_USER` / `REGISTRY_PASSWORD`: an account allowed to push to `registry.schawnndev.fr`;
- `KOMODO_WEBHOOK_URL`: the deploy URL above;
- `KOMODO_WEBHOOK_SECRET`: the webhook secret of your Komodo (`KOMODO_WEBHOOK_SECRET` of Komodo core, or
  the custom secret set on the stack).

The workflows call the webhook once the image is published. Do not also add a GitHub webhook to the
repository settings: it would redeploy before the new image exists. Pull requests only run the tests
(with a throwaway Postgres for the database tests).

### Rolling back

Set `BACK_TAG` or `FRONT_TAG` to an older image of that repository, `sha-<commit>` or a version tag
(`v1.2.0`, published by pushing that git tag), and deploy; set it back to `latest` afterwards. A
backend rollback across a database migration needs the database restored from a backup taken before it.

## Backups

The nightly script of the VPS (`vps-backups/dump-all.sh`, cron at 04:00) dumps the database with
`pg_dump` inside the postgres container, checks the archive, and copies `data/attachments`, into
`/home/dev/matthieu/infra/backups/dumps/purch/<date>/` (`purch.dump`, `attachments/`), keeping the last 7.
It finds the database through the stack's compose labels (project `purch`, service `postgres`).

A dump made by hand, e.g. before an upgrade:

```bash
docker exec purch-postgres-1 sh -c 'pg_dump -Fc --no-owner -U "$POSTGRES_USER" "$POSTGRES_DB"' > purch-$(date +%F).dump
```

### Restoring

From a dump folder, on the server (the stack deployed and its database running; after losing the whole
server, deploy the stack first, then do this):

```bash
D=/home/dev/matthieu/infra/backups/dumps/purch/2026-10-29
```

1. Stop the backend and the frontend, keep the database running:

   ```bash
   docker stop purch-backend-1 purch-frontend-1
   ```
2. Recreate an empty database and load the dump:

   ```bash
   docker exec purch-postgres-1 sh -c 'dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
   ```
   ```bash
   docker exec -i purch-postgres-1 sh -c 'pg_restore --no-owner --exit-on-error -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < "$D/purch.dump"
   ```
3. Put the files back (over the current ones; files the database no longer knows are harmless):

   ```bash
   docker run --rm -v "$D":/b:ro -v /home/dev/matthieu/purch/data:/data alpine:3.20 cp -a /b/attachments/. /data/attachments/
   ```
4. Start them again (or redeploy the stack in Komodo):

   ```bash
   docker start purch-backend-1 purch-frontend-1
   ```

The backend starts on the restored schema; it only applies the migrations newer than the backup.

### Changing the database password

Postgres keeps the password it was first started with. To change it, update the database first, then
the Komodo variable, then redeploy:

```bash
docker exec -it purch-postgres-1 psql -U purch -d purch -c "ALTER USER purch PASSWORD 'the-new-password'"
```
