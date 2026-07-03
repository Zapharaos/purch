# Purch Backend

Go backend scaffolded from the `zensus-backend` codebase, trimmed down to a
minimal **auth + config** skeleton. All product/business domains
(clients, ateliers, billing, portal, emails, data-rights, etc.) have been
removed, along with the OTP and mailer layers.

## What's included

- **Config** — Viper-based config (`config/config.yaml`, `config.prod.yml`) with
  `PURCH_`-prefixed env overrides.
- **App bootstrap** — logger, translations, Postgres + Redis init and health
  monitoring, GeoIP.
- **Auth** — email/password login issuing a JWT, per-session tracking &
  revocation, bulk token invalidation, per-IP rate limiting, soft-lock on
  repeated failures, and a login audit trail (`auth/events`).
- **SSO (OIDC)** — backend-driven Authorization Code + PKCE login against any
  OpenID Connect issuer (Authelia, Authentik, Keycloak…), with account linking
  by email and JIT provisioning. See `auth/sso` and `auth.sso` in config.
- **RBAC** — users, roles and permissions with an admin management API.
- **User account** — self profile read/update/delete, password change,
  session listing/revocation, direct registration.

## Removed vs. source

Removed domains: announcements, ateliers, billing, breach, clients, datarights,
deletions, emails, jobs, leads, legal, mailer, portal, prefs, secmon, stats,
statuses, tags, tasks — plus `analytics`, `mcp`, OTP flows and the mailer.

## Layout

```
main.go                 # entrypoint
config/                 # yaml config + translations
migrations/             # single consolidated base schema + seeds
internal/
  app/                  # bootstrap, config, db wiring
  auth/                 # auth, users, roles, permissions, events
  database/             # postgres, redis, geoip
  handlers/             # http handlers (auth, users, roles, permissions)
  router/               # chi routing (public / admin / user)
  ctxkeys/ utils/       # shared helpers
```

## Run

```bash
go build ./...
make run        # or: go run .
```

Requires Postgres and Redis (see `docker-compose.dev.yml`). Migrations and seeds
run on startup when enabled in config.

## HTTP surface

```
GET    /api/v1/health
POST   /api/v1/auth/token                    # login → JWT
POST   /api/v1/auth/register                 # if auth.registration.enabled

# SSO / OIDC (if auth.sso.enabled)
GET    /api/v1/auth/sso/{provider}/login     # → redirect to the IdP
GET    /api/v1/auth/sso/{provider}/callback  # IdP redirect → front (?code=ticket)
POST   /api/v1/auth/sso/exchange             # {code} → {token}

# authenticated (Bearer)
GET    /api/v1/user/me
PUT    /api/v1/user/me
DELETE /api/v1/user/me
POST   /api/v1/user/me/logout
PUT    /api/v1/user/me/password
GET    /api/v1/user/me/sessions
DELETE /api/v1/user/me/sessions/{jti}

# admin (Bearer + permissions)
/api/v1/admin/users/...
/api/v1/admin/security/role/...
/api/v1/admin/security/permission/...
```
