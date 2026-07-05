# purch-ui

Authentication SPA for the Purch API — Angular 21 (standalone, zoneless, signals), PrimeNG (Aura preset), TailwindCSS, and `@ngx-translate` for runtime i18n.

## Scope

This project currently implements **authentication only**: login (password + SSO),
registration, SSO callback, profile view/edit, account deletion, password change,
and session listing/revocation. No admin / purchases / MCP features yet.

## Requirements

- Node 20+ / npm 10+
- The Purch backend running on `http://localhost:3000` (see the proxy below).

## Getting started

```bash
npm install
npm start          # ng serve with proxy.conf.json, http://localhost:4200
```

`npm start` proxies every `/api` request to `http://localhost:3000` (see
`proxy.conf.json`), so in development the app talks to a relative `/api/v1/...`
base path. For production, set `apiUrl` (host only, no `/api/v1`) in
`src/environments/environment.ts`.

## Architecture

- `src/app/core/api` — generated OpenAPI client (do not edit by hand).
- `src/app/core/auth` — `AuthService` (signals source of truth), `TokenStorage`
  (localStorage by default, swappable for in-memory), functional `authInterceptor`
  (Bearer header + 401 → forceLogout + `ApiError` normalization), and the
  `authGuard` / `guestGuard` functional guards.
- `src/app/core/i18n` — `LanguageService` (persistent fr/en switch) and the
  `errorMessage(code)` helper mapping backend codes to `errors.<code>`.
- `src/app/pages` — standalone, `OnPush` pages (login, register, sso-callback,
  shell, profile, security = change-password + sessions).
- `src/assets/i18n/{fr,en}.json` — translations, including every backend error code.

## Auth model

Single HS256 JWT (12 h), no refresh token, sent as `Authorization: Bearer`.
The token is injected by `authInterceptor` for API requests only. A `401` on an
authenticated call, a password change, or an account deletion all trigger a local
logout + redirect to `/login`.

## Build

```bash
npm run build            # production
npm run build -- -c development
```
