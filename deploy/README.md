# Self-hosting Purch

Prebuilt images are published on GHCR (GitHub Container Registry). Nothing is built on your server: it runs fixed tags.

| Image | Content |
|---|---|
| `ghcr.io/zapharaos/purch` | Backend: HTTP API, MCP server and database migrations, one process |
| `ghcr.io/zapharaos/purch-ui` | Web app and its small Node server, which also forwards `/api` to the backend |

Tags: `vX.Y.Z` for releases, `sha-<commit>` for every commit on `main`. There is no `latest`: always pin a version.
Both images carry the same tags. They are built for `linux/amd64`.

## Install

Requirements: Docker with Compose v2.24 or later, bash, and a reverse proxy with HTTPS in front of the app.

**1. Get the `deploy` folder and fill in `.env`.**

```sh
git clone https://github.com/Zapharaos/purch.git
cd purch/deploy
cp .env.example .env && chmod 600 .env
openssl rand -hex 32      # for POSTGRES_PASSWORD
openssl rand -base64 48   # for PURCH_AUTH_JWT_SIGNING_KEY and PURCH_MCP_TOKEN_SECRET (one each)
openssl rand -base64 32   # for PURCH_AUTH_ENCRYPTION_KEY
openssl rand -hex 12      # for PURCH_AUTH_SUPERUSER_PASSWORD
```

Compose refuses to start while a required secret is empty, and the backend while one is too short. Check the length of
`PURCH_AUTH_ENCRYPTION_KEY` yourself (32 bytes, not 48): with a wrong one the backend starts, but two-factor authentication
and the single sign-on settings are unavailable, with a warning in its logs.

**2. Start.**

```sh
./deploy.sh <version>   # a release tag, or sha-<commit>
```

The app listens on `127.0.0.1`, port `PURCH_PORT` (default `8080`): only the server itself can reach it. From your computer,
open a tunnel with `ssh -L 8080:127.0.0.1:8080 <server>`, then go to `http://localhost:8080`. Log in with
`PURCH_AUTH_SUPERUSER_USERNAME` and `PURCH_AUTH_SUPERUSER_PASSWORD`, then point your reverse proxy to the app.

**Back up `PURCH_AUTH_ENCRYPTION_KEY` outside the server.** It encrypts the two-factor secrets and the SSO client secret:
without it, users with two-factor can only log in with a recovery code, or once an administrator turns it off for them.

Check: `curl https://purch.example.com/api/v1/health` answers 200 (503 when the database does not answer).

## How it starts

1. `postgres` starts and becomes healthy.
2. `purch` applies the migrations of its own version, then starts.
3. `purch-ui` starts once `purch` is healthy, and serves the whole app (`/api` included) on one port.

Only `purch-ui` publishes a port. The database sits on an internal network that only `purch` can reach.

## Update

```sh
./deploy.sh v0.4.2
```

Each run pulls the images, dumps the database to `backups/` (the last 20 are kept), records the current tag, then restarts.

## Roll back

```sh
./deploy.sh rollback                                  # previous tag
./deploy.sh restore backups/purch-...-v0.4.1.sql.gz    # then this, if the bad version migrated the database
```

Migrations are not reverted automatically: restore the dump taken right before the bad deployment, after the rollback.
A restore loads the dump next to the live database, dumps the live one, then swaps them. Anything written since the dump
is gone from the app, but stays in that last dump.

## Backups

`deploy.sh` only dumps the **database**, and to the same disk. Schedule your own copy of these four things to another machine:

- `backups/`: run a deployment of the current tag, or dump at any time. If this command fails, it does not touch `purch.sql.gz`:

  ```sh
  (umask 077; docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --no-owner --compress=gzip' > purch.sql.gz.tmp) \
    && mv purch.sql.gz.tmp purch.sql.gz
  ```

- **Uploaded files** (invoices, photos, logos), in the `purch-prod_data` volume. No dump contains them:

  ```sh
  docker compose exec -T purch tar -cz -C /app/data . > data.tar.gz    # back up
  docker compose exec -T purch tar -xz -C /app/data < data.tar.gz      # restore
  ```

  Copy them at the same time as the database: the database only stores their names.
- `.env`
- `compose.override.yml` and `config.prod.yaml`, if you created them

`docker compose down -v` deletes the volumes, so the database and the files.

## Configuration

- Everything in [`backend/config/config.yaml`](../backend/config/config.yaml) can be overridden from `.env` with the
  `PURCH_` prefix: `logger.level` becomes `PURCH_LOGGER_LEVEL`. Lists are separated by spaces.
- Open the app at `PURCH_PUBLIC_URL` only. When it is `https`, signing in through a plain `http` address does not work: the
  browser does not keep the session.
- Sign-up is closed in `.env.example` (`PURCH_AUTH_REGISTRATION_ENABLED=false`). To let someone create an account, set it to
  `true` and run `docker compose up -d`. Administrators can then close and reopen it in Administration > Overview.
- The administrator is only created while there is no account at all: changing `PURCH_AUTH_SUPERUSER_USERNAME` or
  `PURCH_AUTH_SUPERUSER_PASSWORD` later neither adds an administrator nor changes the password of the first one.
- Uploads: 10 MB per file by default (`PURCH_STORAGE_MAX_UPLOAD_MB`). Your reverse proxy must accept slightly larger bodies.
- Automatic reading of invoices (`PURCH_AI_API_KEY`) and forwarded e-mails (`PURCH_MAIL_INBOX_*`) are off until you fill them
  in: see [DOCUMENTS.md](../backend/docs/DOCUMENTS.md).
- Exchange rates come from the public Frankfurter API (European Central Bank): the backend needs outbound access.
- Session locations need a GeoLite2 country database: mount it on `purch` as `/app/data/geoip/ip-to-country.mmdb`.
- A database outside this stack: set `PURCH_POSTGRES_SSLMODE=verify-full` to encrypt the connection to it.
- Postgres is pinned to a major version. A new major needs a dump and a restore. If you run an image auto-updater, exclude
  this stack: the tag in `.env` is the source of truth.
- Redis is not needed: a single backend keeps its short-lived state in memory.

## Client IP

The login rate limit, the session list and the audit log need the real client IP, which your proxies pass in
`X-Forwarded-For`. `PURCH_TRUSTED_PROXIES` is the number of proxies in front of the API, the UI included. With one reverse
proxy it is `2`. Add 1 per extra proxy (tunnel, CDN).

Too low, all users share a proxy's IP: ten logins per minute for everyone together, and the same address on every session.
Too high, a client can forge its IP. So can anyone who reaches the app without going through your reverse proxy: this is why
its port is only open to the server itself. If your reverse proxy runs in a container, use its network (see
[Host-specific settings](#host-specific-settings)). If it runs on another machine, open the port in `compose.override.yml`,
and let only that machine reach it with your firewall (Docker bypasses `ufw` rules):

```yaml
services:
  purch-ui:
    ports: !override
      - "192.168.1.10:8080:4000"   # the address of this server on your private network
```

## Single sign-on

Any OpenID Connect provider works (Authelia, Authentik, Keycloak...). An account is linked by its email, which the
provider must report as verified. An LDAP directory such as LLDAP is not one: put a
provider in front of it.

In the provider, declare a confidential client with the authorization code flow, the scopes `openid profile email` and
this redirect URI, where `authelia` is the key you choose below:

```
https://purch.example.com/api/v1/auth/sso/authelia/callback
```

Then either fill in **Administration > Single sign-on** in the app (its redirect URI ends with `/sso/panel/callback`), or keep
the settings on the server: copy [`backend/config/config.prod.yaml`](../backend/config/config.prod.yaml) next to `compose.yml`,
and replace its `sso` block:

```yaml
  sso:
    enabled: true
    providers:
      authelia:
        name: "Authelia"   # button of the login page
        issuer: "https://auth.example.com"
        client_id: "purch"
        redirect_url: "https://purch.example.com/api/v1/auth/sso/authelia/callback"
```

Mount it in `compose.override.yml`:

```yaml
services:
  purch:
    volumes:
      - ./config.prod.yaml:/app/config/config.prod.yaml:ro
```

Put the client secret in `.env` as `PURCH_AUTH_SSO_PROVIDERS_AUTHELIA_CLIENT_SECRET`, then run `docker compose up -d`.

By default, only people who already have a Purch account can sign in this way. To give one to everybody the provider lets in,
turn on **Create an account on first sign-in** in the administration, or set
`PURCH_AUTH_SSO_PROVIDERS_AUTHELIA_CREATE_ACCOUNTS=true` in `.env` for a provider of the server. The public registration
form can stay closed (`PURCH_AUTH_REGISTRATION_ENABLED=false`): the two settings are independent. With a provider open to
anyone, such as Google, leave it off, or restrict it with the allowed roles of the administration.

At the first single sign-on of an existing account, its password stops working: the provider is then in charge of the login.
Accounts with the `super_admin` role are exempt: they keep their password as long as they have the role, to get in when the provider
is down. The role synchronization never removes the last `super_admin` either. When the provider sends no role claim
at all, a sign-in that would remove a role is refused.

Do not put a second login page (forward authentication) in front of Purch: it would block the MCP clients and the callback.

## Moving an existing database

`restore` also takes a dump made by an older Postgres, for example when you change servers. On the old one:

```sh
docker exec <postgres container> sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --no-owner' | gzip > purch.sql.gz
```

On the new one, reuse the secrets of the old `.env` (new ones would sign everyone out and revoke the MCP tokens), then:

```sh
./deploy.sh <version>
./deploy.sh restore purch.sql.gz
docker compose exec -T purch tar -xz -C /app/data < data.tar.gz   # made from the old data folder: tar -cz -C <folder> .
```

## Host-specific settings

`docker compose` automatically merges a `compose.override.yml` placed next to `compose.yml`. It is ignored by git:
put there what only concerns your server. Example, to reach the app through the network of a reverse proxy only:

```yaml
services:
  purch-ui:
    ports: !reset []
    networks: [proxy]
networks:
  proxy:
    external: true
```
