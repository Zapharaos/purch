# Purch UI

The Purch web app: Angular 21 (standalone, zoneless, signals), PrimeNG (Aura preset, emerald theme), Tailwind CSS and
`@ngx-translate`. It is installable (PWA).

## Run

Requires Node 24 or later, and the [backend](../backend/README.md) on `http://localhost:3000`.

```bash
npm ci
npm start       # http://localhost:4200, proxies /api to the backend (proxy.conf.json)
npm run build   # production build in dist/
npm test        # tests of server.mjs, after a build
npm run e2e     # browser tests of the main flows, after a build
```

The browser tests (`e2e/`, Playwright) start the backend and the built app themselves, on ports 3100 and 4100. Before the
first run, install the browser and create their database, which is separate from yours:

```bash
npx playwright install chromium
docker compose -f ../backend/docker-compose.dev.yml exec postgres createdb -U postgres purch_e2e
```

`apiUrl` in `src/environments` is empty in development and in production: the app calls `/api` on its own origin.

## Layout

| Folder | Content |
|---|---|
| `src/app/core/api` | Client generated from `backend/docs/swagger.yaml`, never edited by hand (steps in [CLAUDE.md](../CLAUDE.md)) |
| `src/app/core` | Authentication, language, theme, command palette, notifications, PWA updates |
| `src/app/shared` | Components and helpers used by several pages |
| `src/app/pages` | One folder per screen: dashboard, purchases, subscriptions, documents, notebooks, wishlists, analytics, admin... |
| `src/assets/i18n` | Translations, English and French, including every backend error code |

The conventions are in [CLAUDE.md](CLAUDE.md).

## Authentication

The backend issues a 12-hour JWT, without refresh token, in an HttpOnly cookie: the app cannot read it, and the browser
sends it with the API requests. `localStorage` only remembers that a session was opened (`purch_signed_in`), so that the
installed app still opens offline. A 401 logs the user out and returns to `/login`.

## Docker image

`Dockerfile` builds the app and serves it with `server.mjs`, a small Express server. It holds the `/api` proxy, the app
route fallback, the cache rules and the security headers. `API_PROXY_TARGET` is the address of the backend. A new external
script, font or API needs a change to its Content-Security-Policy. See [deploy/README.md](../deploy/README.md) to run it.
