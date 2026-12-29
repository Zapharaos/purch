# Purch Backend

Go backend for the **purch** app — purchase tracking with auth, SSO and MCP.

## What's included

- **Config** — Viper-based config (`config/config.yaml`, `config.prod.yaml`) with
  `PURCH_`-prefixed env overrides.
- **App bootstrap** — logger, translations, Postgres + Redis init and health
  monitoring, GeoIP.
- **Auth** — email/password login issuing a JWT (HttpOnly cookie in a browser), per-session tracking &
  revocation, bulk token invalidation, per-IP rate limiting, soft-lock on
  repeated failures, and an audit trail of the logins, account and administration changes
  (`auth/events`, `audit`), kept one year; plain IP addresses are cleared after 7 days.
- **Two-factor** — TOTP codes (authenticator app) and single-use recovery codes. See
  `auth/twofactor` and `totp`.
- **SSO (OIDC)** — backend-driven Authorization Code + PKCE login against any
  OpenID Connect issuer (Authelia, Authentik, Keycloak…), with account linking
  by email and, when allowed (`create_accounts`), JIT provisioning. Providers come from the config
  (`auth.sso`) or from the administration. See `auth/sso`.
- **RBAC** — users, roles and permissions with an admin management API.
- **User account** — self profile read/update/delete, password change,
  session listing/revocation, direct registration.
- **Purchases** — per-user purchase tracking (prices, cashback, refunds, resales,
  status workflow, brand/platform/broker, single category & multiple tags,
  attachments) with CRUD, PATCH, filtered/paginated listing, aggregate stats and
  analytics (breakdown by month/reference/status, Pareto concentration, histogram).
- **Refunds & resales** — sub-resources on a purchase, all editable (PUT): refunds
  (partial, optionally per item with a quantity) and resale events (per item(s), with a quantity) (gross − commission − fees = net proceeds), feeding
  *realized* margin/ROI alongside the *potential* retail-based figures.
- **Subscriptions** — recurring purchase templates; a background job generates one
  purchase per due occurrence and advances the schedule.
- **Shared references** — application-wide crowd-sourced catalog (brands, platforms,
  brokers, payment methods) with per-entry logos, find-or-create for any user, and
  admin merge/lock. Private references (category, tag) stay per-user.
- **Export** — the filtered purchase set as CSV or XLSX, one row per purchase or per
  item, with localized column labels and a locale-aware CSV separator/decimal mark.
- **Documents** — attachments (invoices, proofs) with background text extraction
  (`pdftotext` / OCR) feeding full-text search, and an inbox where dropped or
  e-mailed invoices are read by Claude into pre-filled purchase drafts. See
  [docs/DOCUMENTS.md](docs/DOCUMENTS.md) (API key, IMAP, OCR setup).
- **Households** — users supervising their purchases together: owner/admin/member roles, invitations by e-mail with in-app
  notifications, per-purchase sharing (new purchases auto-shared through a DB
  trigger unless the member opts out), a read-only shared feed with per-member
  totals, and access to the shared purchases' documents.
- **Notebooks** — per-project mini ledgers (a self-built PC, a bike…): a notebook has
  its own sections (CPU, GPU, RAM…) and files whole purchases or single items of
  them, with totals per section (items get their share of order-level shipping,
  discounts, cashback and refunds), an optional budget and archiving. Each entry has a status (in use, replaced, sold or
  given away, lost) so the current build is totalled apart from the project history. Filed
  purchases stay in the global list (`notebookIds` filter, notebook badges). A notebook can also
  file a subscription: every charge it generates counts, and its running monthly/yearly cost
  is shown apart while it is active.
- **MCP** — a Model Context Protocol server exposing the purchases domain to LLM
  agents, authenticated with dedicated MCP tokens. See [docs/MCP.md](docs/MCP.md).

## Layout

```
main.go                 # entrypoint
config/                 # yaml config + translations (en, fr)
migrations/             # goose SQL migrations + seeds
internal/
  app/                  # bootstrap, config, db wiring, i18n
  auth/                 # auth, users, roles, permissions, events, sso, mcp tokens
  database/             # postgres, redis, geoip
  purchases/            # purchases domain: model, repository, filters, subscriptions
  handlers/             # http handlers (+ render helpers)
  mcp/                  # Model Context Protocol server + tools
  documents/ invoiceai/ mailin/   # drafts, Claude extraction, IMAP inbound e-mail
  attachmentsvc/ storage/ textextract/ logosvc/   # documents, blob storage, OCR, logos
  router/               # chi routing (public / admin / user)
  kvstore/ utils/       # shared helpers
```

## Run

```bash
cp .env.example .env
docker compose -f docker-compose.dev.yml up -d postgres   # host port 5435
go run .                                                  # http://localhost:3000
```

Redis is optional. Migrations and seeds run on startup when enabled in config.

To self-host Purch, see [deploy/README.md](../deploy/README.md).

## HTTP surface

```
GET    /api/v1/health
POST   /api/v1/auth/token                    # login → JWT, or a challenge with two-factor
POST   /api/v1/auth/token/2fa                # {challengeToken, code} → JWT
GET    /api/v1/auth/config                   # signup open? SSO providers
POST   /api/v1/auth/register                 # unless closed by auth.registration.enabled or an administrator

# SSO / OIDC
GET    /api/v1/auth/sso/{provider}/login     # → redirect to the IdP
GET    /api/v1/auth/sso/{provider}/callback  # IdP redirect → front (?code=ticket)
POST   /api/v1/auth/sso/exchange             # {code} → {token}, or a challenge with two-factor

# authenticated (Bearer)
GET    /api/v1/user/me
PUT    /api/v1/user/me
DELETE /api/v1/user/me
POST   /api/v1/user/me/logout
PUT    /api/v1/user/me/password
PUT    /api/v1/user/me/email
GET    /api/v1/user/me/2fa                   # + setup, disable, recovery-codes
GET    /api/v1/user/me/sessions
DELETE /api/v1/user/me/sessions/{jti}

# purchases (Bearer, scoped to the current user)
GET    /api/v1/user/purchases                 # filtered / paginated list
POST   /api/v1/user/purchases
GET    /api/v1/user/purchases/export          # CSV / XLSX of the filtered set
GET    /api/v1/user/purchases/stats           # aggregate totals, by currency
GET    /api/v1/user/purchases/stats/by-{month|broker|brand|platform|category|cashback-status}
GET    /api/v1/user/purchases/stats/histogram
GET    /api/v1/user/purchases/stats/concentration/by-{broker|brand|category}   # Pareto
GET    /api/v1/user/purchases/{id}
PATCH  /api/v1/user/purchases/{id}
DELETE /api/v1/user/purchases/{id}
GET    /api/v1/user/purchases/{id}/attachments
POST   /api/v1/user/purchases/{id}/attachments
GET    /api/v1/user/purchases/{id}/attachments/{attachmentId}   # download
DELETE /api/v1/user/purchases/{id}/attachments/{attachmentId}
GET    /api/v1/user/purchases/{id}/refunds
POST   /api/v1/user/purchases/{id}/refunds
DELETE /api/v1/user/purchases/{id}/refunds/{refundId}
GET    /api/v1/user/purchases/{id}/resales
POST   /api/v1/user/purchases/{id}/resales
DELETE /api/v1/user/purchases/{id}/resales/{resaleId}

# subscriptions (recurring purchase templates)
GET    /api/v1/user/subscriptions
POST   /api/v1/user/subscriptions
GET    /api/v1/user/subscriptions/commitment  # monthly-normalized recurring commitment
GET    /api/v1/user/subscriptions/{id}
PUT    /api/v1/user/subscriptions/{id}
DELETE /api/v1/user/subscriptions/{id}
POST   /api/v1/user/subscriptions/{id}/generate

# references (private, per-user)                # category|tag
GET    /api/v1/user/references/{kind}
POST   /api/v1/user/references/{kind}
PUT    /api/v1/user/references/{kind}/{id}
DELETE /api/v1/user/references/{kind}/{id}

# shared references (global catalog)             # brand|platform|broker|payment_method
GET    /api/v1/user/shared-references/{kind}
POST   /api/v1/user/shared-references/{kind}              # find-or-create
GET    /api/v1/user/shared-references/{kind}/{id}/logo
POST   /api/v1/user/shared-references/{kind}/{id}/logo

# documents & drafts — see docs/DOCUMENTS.md
GET    /api/v1/user/documents                 # library, full-text search
GET    /api/v1/user/drafts                    # inbox
POST   /api/v1/user/drafts                    # upload → read in the background
POST   /api/v1/user/drafts/{id}/complete      # attach to the created purchase
GET    /api/v1/user/me/inbox                  # personal forwarding address

# households (members see shared purchases read-only)
GET    /api/v1/user/households                # mine, with members & invitations
POST   /api/v1/user/households
POST   /api/v1/user/households/{id}/invitations           # {email}
GET    /api/v1/user/households/{id}/purchases             # shared feed
GET    /api/v1/user/households/{id}/summary               # totals per member
GET    /api/v1/user/household-invitations                 # addressed to me
POST   /api/v1/user/household-invitations/{id}/accept
PUT    /api/v1/user/purchases/{id}/households             # choose who sees it

# notebooks (per-project mini ledgers over purchases)
GET    /api/v1/user/notebooks                 # cards with totals
POST   /api/v1/user/notebooks
GET    /api/v1/user/notebooks/{id}            # sections, entries, totals
POST   /api/v1/user/notebooks/{id}/sections   # {name, color}
PUT    /api/v1/user/notebooks/{id}/sections/order
POST   /api/v1/user/notebooks/{id}/entries    # {purchaseId, itemIds?, sectionId?} or {subscriptionId, sectionId?}
PATCH  /api/v1/user/notebooks/{id}/entries/{entryId}  # move / note
GET    /api/v1/user/purchases/{id}/notebooks  # where a purchase is filed
GET    /api/v1/user/subscriptions/{id}/notebooks  # where a subscription is filed

# MCP tokens (Bearer) + MCP endpoint (MCP token)
GET    /api/v1/user/mcp/tokens
POST   /api/v1/user/mcp/tokens                # returns the plaintext token once
DELETE /api/v1/user/mcp/tokens/{id}
POST   /api/v1/mcp                            # Model Context Protocol — see docs/MCP.md

# admin (Bearer + permissions)
/api/v1/admin/users/...
/api/v1/admin/security/role/...
/api/v1/admin/security/permission/...
/api/v1/admin/references/{kind}/...           # shared-reference CRUD, merge, lock, logo
```
