# Build stage: the production bundle of the app (with its service worker)
FROM node:22.21-alpine AS build

WORKDIR /app

# Dependencies first, for better layer caching
COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npx ng build --configuration production

# Serve stage: static files and the /api forward, behind the reverse proxy that handles HTTPS
FROM caddy:2.10-alpine

COPY Caddyfile /etc/caddy/Caddyfile
COPY --from=build /app/dist/purch-ui/browser /srv

EXPOSE 80
