// Production server of the web app: serves the built files and forwards /api to the backend, so everything
// shares one origin. In development, `npm start` does both.
import { request } from 'node:http';
import { join } from 'node:path';
import compression from 'compression';
import express from 'express';

const root = join(import.meta.dirname, 'dist/purch-ui/browser');
const api = new URL(process.env.API_PROXY_TARGET || 'http://localhost:3000');

// A new external script, font or API used by the app must be added here
const contentSecurityPolicy = [
  "default-src 'self'",
  "script-src 'self'",
  "style-src 'self' 'unsafe-inline'", // PrimeNG injects styles
  "font-src 'self' data:",
  "img-src 'self' data: blob: https:", // map tiles and flags
  "media-src 'self' blob:",
  "frame-src 'self' blob:", // document viewer
  "worker-src 'self'",
  "object-src 'none'",
  "base-uri 'self'",
  "form-action 'self'",
  "frame-ancestors 'none'",
].join('; ');

const app = express();
app.disable('x-powered-by');

app.use((_req, res, next) => {
  res.set({
    'Content-Security-Policy': contentSecurityPolicy,
    'Referrer-Policy': 'strict-origin-when-cross-origin',
    'X-Content-Type-Options': 'nosniff',
    'Cross-Origin-Opener-Policy': 'same-origin',
    'Permissions-Policy': 'camera=(self), microphone=(), geolocation=()', // receipt capture
    'X-Robots-Tag': 'noindex, nofollow', // a private instance
  });
  next();
});

app.use('/api', (req, res) => {
  // The backend takes the client IP from here (login rate limit, sessions, audit log)
  const forwardedFor = [req.headers['x-forwarded-for'], req.socket.remoteAddress].filter(Boolean).join(', ');
  const upstream = request(
    {
      hostname: api.hostname,
      port: api.port || 80,
      method: req.method,
      path: req.originalUrl,
      headers: { ...req.headers, 'x-forwarded-for': forwardedFor },
    },
    (answer) => {
      const { connection, ...headers } = answer.headers; // about the backend's connection, not the client's
      res.writeHead(answer.statusCode, headers);
      answer.on('error', () => res.destroy());
      answer.pipe(res);
    },
  );
  // The backend may answer (413...) and close before it has read the whole body. Read the rest: closing on a
  // client that is still sending would make it lose the answer.
  upstream.on('close', () => {
    req.unpipe(upstream);
    req.resume();
  });
  upstream.on('error', (err) => {
    if (res.headersSent) return;
    console.error(`API proxy: ${err.message}`);
    res.status(502).end();
  });
  res.on('close', () => {
    if (!res.writableFinished) upstream.destroy(); // the client left
  });
  req.pipe(upstream);
});

app.use(compression());

// File names hashed by Angular (outputHashing) never change content. The rest is revalidated.
const hashed = /-[A-Z0-9]{8}\.\w+$/;
app.use(
  express.static(root, {
    redirect: false,
    cacheControl: false,
    setHeaders: (res, path) =>
      res.set('Cache-Control', hashed.test(path) ? 'public, max-age=31536000, immutable' : 'no-cache'),
  }),
);

// The app has its own routes, so any other path gets index.html, except a built file of another version
app.get('/{*path}', (req, res) => {
  if (hashed.test(req.path)) return res.sendStatus(404);
  res.sendFile('index.html', { root, cacheControl: false, headers: { 'Cache-Control': 'no-cache' } });
});

// IPv4 only: on "::" the client addresses would read "::ffff:172.16.42.1"
export const server = app.listen(process.env.PORT || 4000, '0.0.0.0', () =>
  console.log(`Web app on port ${server.address().port}, /api forwarded to ${api.origin}`),
);
server.requestTimeout = 0; // the default would cut uploads longer than 5 minutes

process.on('SIGTERM', () => server.close(() => process.exit()));
