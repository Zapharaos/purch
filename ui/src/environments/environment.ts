export const environment = {
  production: true,
  /**
   * API host WITHOUT the /api/v1 suffix: the generated OpenAPI client already
   * prefixes every path with /api/v1. Empty = same origin: in production the
   * frontend container (Caddyfile) serves the app and forwards /api to the backend.
   */
  apiUrl: '',
};
