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

In production the backend refuses to start with a default or weak secret, administrator password or
database password, and lists the offending settings in its log.

## 1. Secrets: a file on the server

The secrets are neither in git nor in Komodo: they live in `/home/dev/matthieu/purch/.env` on the
server, read by the `postgres` and `backend` containers (`env_file` in `compose.yaml`; the frontend gets
none). Create the folders and that file once, from your computer:

```bash
ssh dev@server mkdir -p /home/dev/matthieu/purch/postgres /home/dev/matthieu/purch/data /home/dev/matthieu/purch/logs
```

```bash
ssh dev@server 'bash -s' < deploy/make-env.sh you@example.com
```

[`make-env.sh`](make-env.sh) generates every secret on the server (they never leave it), writes the file
with mode 600 and prints the administrator password once: note it. It refuses to overwrite an existing
file.

| Line | What |
|---|---|
| `POSTGRES_PASSWORD`, `PURCH_POSTGRES_PASSWORD` | password of the `purch` database user (the same value, read by Postgres and by the API) |
| `PURCH_AUTH_JWT_SIGNING_KEY` | signs the login tokens |
| `PURCH_MCP_TOKEN_SECRET` | hashes the MCP tokens |
| `PURCH_AUTH_SUPERUSER_USERNAME`, `PURCH_AUTH_SUPERUSER_PASSWORD` | administrator account created on first start |
| `PURCH_AUTH_REGISTRATION_ENABLED` | sign-up page, `false` (see *Accounts*) |
| `PURCH_AI_API_KEY` | optional: automatic reading of invoices (console.anthropic.com → API keys) |
| `PURCH_MAIL_INBOX_*` | optional: forwarded e-mails |

To edit it later (e.g. add the Anthropic key), then redeploy the stack:

```bash
ssh -t dev@server nano /home/dev/matthieu/purch/.env
```

**Keep the values.** Changing `PURCH_AUTH_JWT_SIGNING_KEY` signs everyone out; changing
`PURCH_MCP_TOKEN_SECRET` invalidates every MCP token; the database password is written into the database
on its first start and changing it afterwards needs an `ALTER USER` (see *Changing the database
password*). The file is not in the nightly backups (they hold the data, not the keys): keep a copy in
your password manager.

The file is read by Komodo's agent (periphery) when it runs `docker compose`. If periphery runs in a
container that does not see `/home/dev/matthieu`, put the file under a folder it mounts (e.g.
`/etc/komodo/secrets/purch.env`, with `PURCH_ENV_FILE=` in front of the `make-env.sh` command) and set
`PURCH_ENV_FILE` to that path in the stack's environment.

## 2. The Komodo stack

Container names are fixed (`purch-postgres`, `purch-backend`, `purch-frontend`) whatever the stack is
called; the commands below and the backup script use them.

The stack runs in `/home/dev/matthieu/purch`, next to its data and secrets file:

- **Run Directory**: `/home/dev/matthieu/purch`
- **File Paths**: `docker-compose.yml`, a copy of [`compose.yaml`](compose.yaml) put there once:

  ```bash
  scp deploy/compose.yaml dev@server:/home/dev/matthieu/purch/docker-compose.yml
  ```

  Copy it again when `deploy/compose.yaml` changes (new setting, new service); new images need nothing,
  the webhook redeploys them.
- **Env File Path**: Komodo writes the stack's **Environment** there (e.g. `komodo.env`). Nothing is
  required in it; optional, non-secret: `BACK_TAG` / `FRONT_TAG` (rollback), `PURCH_DOMAIN` (default
  `purch.freits.fr`), `PURCH_ENV_FILE` (another location for the secrets file).
- **Additional Env Files**: not needed. The containers get the secrets through `env_file` in the compose
  file; listing `.env` here as well is harmless (it only makes its values available to `${…}` in the
  compose file, which uses none of them).
- **Registry**: the Komodo account of `registry.schawnndev.fr`.

Alternatively, take the compose file from git so that it follows the repository by itself: **Source** Git
repo `Zapharaos/purch-backend`, branch `main`, **Run Directory** `deploy`, **File Paths** `compose.yaml`.
The secrets file stays at `/home/dev/matthieu/purch/.env` (absolute path in `env_file`).

The DNS record of `purch.freits.fr` must point to the server in Cloudflare. Caddy picks the site up from
the labels once the stack runs.

Then deploy the stack. On first start the backend creates the database tables, the base roles and the
administrator account; sign in with it at https://purch.freits.fr. Without the secrets file, Komodo
reports `env file ... not found` and starts nothing.

### Accounts

Sign-up is closed (`PURCH_AUTH_REGISTRATION_ENABLED=false`): an open sign-up page on a public server lets
anyone use the instance and its paid AI reading. To let someone create an account (e.g. to join your
household), set it to `true` in the secrets file, redeploy, let them sign up, then set it back to
`false` and redeploy.

### Optional features

- **Automatic reading of invoices**: uncomment `PURCH_AI_API_KEY=` in the secrets file, paste the key,
  redeploy. Documents are sent to the Anthropic API; without a key they are kept and filled in by hand.
- **Forwarded e-mails**: a dedicated mailbox whose provider delivers `factures+anything@…` to
  `factures@…` (sub-addressing) or a catch-all; uncomment and fill the `PURCH_MAIL_INBOX_*` lines.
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
It finds the database by its container name, `purch-postgres`.

A dump made by hand, e.g. before an upgrade:

```bash
docker exec purch-postgres sh -c 'pg_dump -Fc --no-owner -U "$POSTGRES_USER" "$POSTGRES_DB"' > purch-$(date +%F).dump
```

### Restoring

From a dump folder, on the server (the stack deployed and its database running; after losing the whole
server, deploy the stack first, then do this):

```bash
D=/home/dev/matthieu/infra/backups/dumps/purch/2026-10-29
```

1. Stop the backend and the frontend, keep the database running:

   ```bash
   docker stop purch-backend purch-frontend
   ```
2. Recreate an empty database and load the dump:

   ```bash
   docker exec purch-postgres sh -c 'dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
   ```
   ```bash
   docker exec -i purch-postgres sh -c 'pg_restore --no-owner --exit-on-error -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < "$D/purch.dump"
   ```
3. Put the files back (over the current ones; files the database no longer knows are harmless):

   ```bash
   docker run --rm -v "$D":/b:ro -v /home/dev/matthieu/purch/data:/data alpine:3.20 cp -a /b/attachments/. /data/attachments/
   ```
4. Start them again (or redeploy the stack in Komodo):

   ```bash
   docker start purch-backend purch-frontend
   ```

The backend starts on the restored schema; it only applies the migrations newer than the backup.

### Changing the database password

Postgres keeps the password it was first started with. To change it, set the new one in the database,
then put it on the two password lines of the secrets file, then redeploy:

```bash
new=$(openssl rand -hex 24); echo "$new"
```
```bash
docker exec purch-postgres psql -U purch -d purch -c "ALTER USER purch PASSWORD '$new'"
```
