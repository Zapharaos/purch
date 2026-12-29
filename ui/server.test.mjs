// Needs a build: npm run build && npm test
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';
import { createServer } from 'node:http';
import { once } from 'node:events';
import { after, test } from 'node:test';

const backend = createServer((req, res) => {
  if (req.url === '/api/too-large') {
    // Like Go's http.Server: answers without reading the body, and closes a little later
    req.socket.write('HTTP/1.1 413 Too Large\r\nConnection: close\r\nContent-Length: 9\r\n\r\ntoo large');
    setTimeout(() => req.socket.destroy(), 200);
    return;
  }
  res.setHeader('Content-Type', 'application/json');
  res.end(JSON.stringify({ url: req.url, host: req.headers.host, forwardedFor: req.headers['x-forwarded-for'] }));
}).listen(0, '127.0.0.1');
await once(backend, 'listening');
process.env.API_PROXY_TARGET = `http://127.0.0.1:${backend.address().port}`;
process.env.PORT = '0';
const { server } = await import('./server.mjs');
if (!server.listening) await once(server, 'listening');
const url = `http://127.0.0.1:${server.address().port}`;

after(() => {
  for (const s of [server, backend]) {
    s.close();
    s.closeAllConnections();
  }
});

test('serves the app and its routes', async () => {
  const bundle = readdirSync(new URL('dist/purch-ui/browser', import.meta.url)).find((f) => /^main-.*\.js$/.test(f));
  for (const [path, status, type, cache] of [
    ['/', 200, 'text/html', 'no-cache'],
    ['/app/purchases/42', 200, 'text/html', 'no-cache'],
    ['/manifest.webmanifest', 200, 'application/manifest+json', 'no-cache'],
    ['/assets/i18n/fr.json', 200, 'application/json', 'no-cache'],
    [`/${bundle}`, 200, 'text/javascript', 'public, max-age=31536000, immutable'],
    ['/main-ZZZZ9999.js', 404, 'text/plain', null],
  ]) {
    const res = await fetch(url + path);
    assert.equal(res.status, status, path);
    assert.ok(res.headers.get('content-type').startsWith(type), path);
    assert.equal(res.headers.get('cache-control'), cache, path);
    assert.match(res.headers.get('content-security-policy'), /frame-ancestors 'none'/);
  }
});

test('forwards /api with the client address appended', async () => {
  const res = await fetch(`${url}/api/v1/x?y=1`, { headers: { 'X-Forwarded-For': '203.0.113.7' } });
  assert.deepEqual(await res.json(), {
    url: '/api/v1/x?y=1',
    host: new URL(url).host,
    forwardedFor: '203.0.113.7, 127.0.0.1',
  });
  assert.equal(res.headers.get('x-content-type-options'), 'nosniff');
});

test('answers 502 when the backend is down', async () => {
  const { port } = backend.address();
  backend.close();
  backend.closeAllConnections();
  assert.equal((await fetch(`${url}/api/v1/x`)).status, 502);
  backend.listen(port, '127.0.0.1');
  await once(backend, 'listening');
});

test('passes on an answer sent before the end of the body', async () => {
  const res = await fetch(`${url}/api/too-large`, { method: 'POST', body: new Uint8Array(20_000_000) });
  assert.equal(res.status, 413);
  assert.equal(await res.text(), 'too large');
});
