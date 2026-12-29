import { createHmac } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { APIRequestContext, expect, Page, test } from '@playwright/test';

const admin = { email: 'admin', password: 'admin' };

/** The database is kept between runs: names must not repeat. */
const unique = (name: string) => `${name} ${Date.now()}`;

// Button names are matched by their end: PrimeNG icons add a character in front of the label.
/** PrimeNG and the forms do not tie every label to its control: the control name is the stable handle. */
const control = (page: Page, name: string) => page.locator(`[formcontrolname="${name}"]`);

async function fillLogin(page: Page, password: string): Promise<void> {
  await page.getByLabel('Email address').fill(admin.email);
  await page.locator('#password').fill(password);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
}

async function login(page: Page): Promise<void> {
  await page.goto('/login');
  await fillLogin(page, admin.password);
  await expect(page).toHaveURL(/\/app\//);
}

/** Headers of a signed-in API client, to prepare data and to check what was saved. */
async function apiSession(request: APIRequestContext): Promise<Record<string, string>> {
  const { token } = await (await request.post('/api/v1/auth/token', { data: admin })).json();
  return { Authorization: `Bearer ${token}` };
}

/** Current code of an authenticator app (RFC 6238). */
function totp(secret: string): string {
  const bits = [...secret].map((c) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0')).join('');
  const key = Buffer.from((bits.match(/.{8}/g) ?? []).map((b) => parseInt(b, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)));
  const hash = createHmac('sha1', key).update(counter).digest();
  const value = hash.readUInt32BE(hash[19] & 15) & 0x7fffffff;
  return String(value % 1_000_000).padStart(6, '0');
}

test('welcomes a visitor in the language of the browser, on a phone too', async ({ browser }) => {
  for (const [locale, lang, heading, net, signIn] of [
    ['fr-CH', 'fr', /Payé 429,00\s€/, /257,55\s€/, 'Se connecter'],
    ['de-DE', 'en', /You paid €429.00/, /€257.55/, 'Sign in'],
  ] as const) {
    const visitor = await browser.newContext({
      locale,
      viewport: { width: 320, height: 640 },
      storageState: { cookies: [], origins: [] },
    });
    const page = await visitor.newPage();
    await page.goto('/');
    await expect(page.locator('html')).toHaveAttribute('lang', lang);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(heading);
    await page.getByRole('checkbox').last().check();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(net);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.getByRole('link', { name: signIn }).first().click();
    await expect(page).toHaveURL(/\/login/);
    await visitor.close();
  }
});

test('logs in, without contacting another site', async ({ page, baseURL }) => {
  const external: string[] = [];
  page.on('request', (r) => {
    if (r.url().startsWith('http') && !r.url().startsWith(baseURL!)) external.push(r.url());
  });

  await page.goto('/app/purchases');
  await expect(page).toHaveURL(/\/login/);
  await fillLogin(page, 'wrong-password');
  await expect(page.getByRole('alert').first()).toContainText('Invalid email address or password');
  await fillLogin(page, admin.password);
  await expect(page).toHaveURL(/\/app\//);

  const fonts = await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family.replaceAll('"', ''));
  });
  expect(fonts).toContain('Inter Variable');
  expect(external).toEqual([]);
});

test('keeps the session out of reach of the page, until the sign-out', async ({ page, context }) => {
  await page.addInitScript(() => localStorage.setItem('purch_token', 'old')); // left by an older version
  const answered = page.waitForResponse((r) => r.url().endsWith('/auth/token'));
  await login(page);
  expect(await (await answered).json()).toEqual({});
  const session = (await context.cookies()).find((c) => c.name === 'purch_session')!;
  expect(session).toMatchObject({ httpOnly: true, sameSite: 'Strict' });
  expect(await page.evaluate(() => document.cookie + JSON.stringify(localStorage))).not.toMatch(/eyJ|purch_token|purch_session/);

  await page.goto('/app/profile/account');
  await page.reload();
  const signOut = page.getByRole('main').getByRole('button', { name: 'Sign out' });
  await context.route('**/me/logout', (route) => route.abort());
  await signOut.click();
  await expect(page.getByRole('alert').filter({ hasText: 'Error' })).toBeVisible(); // still signed in, and told so
  await context.unroute('**/me/logout');
  await signOut.click();
  await expect(page).toHaveURL(/\/login/);
  expect((await context.cookies()).map((c) => c.name)).not.toContain('purch_session');
  const reused = await page.request.get('/api/v1/user/me', { headers: { Cookie: `purch_session=${session.value}` } });
  expect(reused.status()).toBe(401);

  await login(page);
  await page.keyboard.press('Control+k');
  await page.keyboard.type('sign out');
  await page.getByRole('dialog').getByRole('button', { name: 'Sign out' }).click();
  await expect(page).toHaveURL(/\/login/);
  expect((await context.cookies()).map((c) => c.name)).not.toContain('purch_session');
});

test('records a purchase with its invoice', async ({ page }) => {
  const label = unique('Headphones');
  await login(page);
  await page.goto('/app/purchases/new');
  await control(page, 'label').first().fill(label);
  const price = control(page, 'priceCents').locator('input');
  await price.click();
  await price.pressSequentially('129.90');
  await price.blur();
  await page.locator('input[type="file"]:not([accept="image/*"])').first().setInputFiles({
    name: 'invoice.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4\n%%EOF\n'),
  });
  const uploaded = page.waitForResponse((r) => r.url().endsWith('/attachments') && r.request().method() === 'POST');
  await page.getByRole('button', { name: /Save$/ }).click();
  expect((await uploaded).ok()).toBeTruthy();

  await expect(page).toHaveURL(/\/app\/purchases\/[0-9a-f-]{36}$/);
  await page.reload(); // what was saved, not what was typed
  await expect(page.getByRole('heading', { name: label })).toBeVisible();
  await expect(page.getByText('€129.90').first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'View document' })).toBeVisible();
});

test('finds a purchase in the list and exports it', async ({ page, request }) => {
  const label = unique('Desk lamp');
  const created = await request.post('/api/v1/user/purchases', {
    headers: await apiSession(request),
    data: { label, priceCents: 4550, currency: 'EUR', status: 'received', purchasedAt: '2026-01-15T00:00:00Z' },
  });
  expect(created.ok(), await created.text()).toBeTruthy();

  await login(page);
  await page.goto('/app/purchases');
  await page.getByPlaceholder(/search/i).first().fill(label);
  await expect(page.getByRole('link', { name: label }).first()).toBeVisible();

  await page.getByRole('button', { name: /Export$/ }).click();
  const dialog = page.getByRole('dialog', { name: 'Export purchases' });
  await dialog.getByText('CSV', { exact: true }).click();
  const download = page.waitForEvent('download');
  await dialog.getByRole('button', { name: /Export$/ }).click();
  const csv = await readFile(await (await download).path(), 'utf8');
  expect(csv).toContain(label);
  expect(csv).toMatch(/45[.,]5/);
});

test('fits a phone, with the whole menu in the bottom bar', async ({ page, request }) => {
  const label = unique('Phone purchase with a name too long for the width of the screen');
  const created = await request.post('/api/v1/user/purchases', {
    headers: await apiSession(request),
    data: { label, priceCents: 123456, currency: 'EUR', status: 'received', purchasedAt: '2026-01-15T00:00:00Z' },
  });
  expect(created.ok()).toBeTruthy();

  await page.setViewportSize({ width: 360, height: 740 });
  await login(page);
  const bar = page.locator('app-bottom-nav > nav');
  await bar.getByRole('link', { name: 'Purchases' }).click();
  await page.getByPlaceholder(/search/i).first().fill(label);

  // The list needs no sideways scroll, and the filters of the desktop toolbar are in the drawer
  const table = page.locator('.table-list');
  await expect(table.getByText(label)).toBeVisible();
  expect(await table.evaluate((el) => el.scrollWidth <= el.parentElement!.clientWidth)).toBe(true);
  await page.locator('app-purchase-filters').getByRole('button', { name: 'Filters' }).click();
  await expect(page.locator('.p-drawer').getByText('Status', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.locator('.p-drawer')).toHaveCount(0);

  await bar.getByRole('button', { name: 'Menu' }).click();
  await page.locator('.p-drawer').getByRole('link', { name: 'Subscriptions' }).click();
  await expect(page).toHaveURL(/\/app\/subscriptions/);
  await expect(page.locator('.p-drawer, .p-drawer-mask')).toHaveCount(0);
});

test('a subscription creates its past purchases', async ({ page, request }) => {
  const label = unique('Streaming');
  await login(page);
  await page.goto('/app/subscriptions/new');
  await control(page, 'label').first().fill(label);
  const amount = control(page, 'amountCents').locator('input');
  await amount.click();
  await amount.pressSequentially('12.99');
  await amount.blur();
  // Two months ago: that day, last month and this month are due
  const start = new Date();
  start.setDate(1);
  start.setMonth(start.getMonth() - 2);
  const date = control(page, 'startAt').locator('input');
  await date.clear();
  await date.pressSequentially(start.toLocaleDateString('en-US', { year: 'numeric', month: '2-digit', day: '2-digit' }));
  await date.press('Enter');
  await date.press('Escape');
  await expect(page.getByText(/3 purchase\(s\) will be created/)).toBeVisible();
  await page.getByRole('button', { name: /Save$/ }).click();
  await expect(page).toHaveURL(/\/app\/subscriptions(\/[0-9a-f-]{36})?$/);

  const headers = await apiSession(request);
  const purchases = await request.get(`/api/v1/user/purchases?q=${encodeURIComponent(label)}`, { headers });
  expect((await purchases.json()).total).toBe(3);
});

test('a guest reserves a gift from a shared wishlist', async ({ page, request, browser, baseURL }) => {
  const [name, gift] = [unique('Birthday'), unique('Board game')];
  const headers = await apiSession(request);
  const created = await request.post('/api/v1/user/wishlists', { headers, data: { name, visibility: 'public' } });
  expect(created.ok(), await created.text()).toBeTruthy();
  const list = await created.json();
  const { shareToken } = await (await request.get(`/api/v1/user/wishlists/${list.id}`, { headers })).json();
  const item = await request.post(`/api/v1/user/wishlists/${list.id}/items`, { headers, data: { label: gift, quantity: 1 } });
  expect(item.ok(), await item.text()).toBeTruthy();

  // The guest has no account
  const guest = await browser.newContext({
    storageState: { cookies: [], origins: [{ origin: baseURL!, localStorage: [{ name: 'purch_lang', value: 'en' }] }] },
  });
  const guestPage = await guest.newPage();
  await guestPage.goto(`/w/${shareToken}`);
  await guestPage.getByRole('button', { name: "I'll get it" }).click();
  const dialog = guestPage.getByRole('dialog');
  await dialog.getByLabel('Your name').fill('Lea');
  await dialog.getByRole('button', { name: "I'll get it" }).click();
  await expect(guestPage.getByText('Reserved by you').first()).toBeVisible();
  await guest.close();

  // Surprise mode is the default: the owner must not learn who reserved, in the page or in the API
  await login(page);
  const detail = page.waitForResponse((r) => r.url().endsWith(`/wishlists/${list.id}`));
  await page.goto(`/app/wishlists/${list.id}`);
  expect(await (await detail).text()).not.toContain('Lea');
  await expect(page.getByText(gift).first()).toBeVisible();
  await expect(page.getByText('Lea', { exact: true })).toHaveCount(0);
  await request.delete(`/api/v1/user/wishlists/${list.id}`, { headers });
});

test('signs in with a second factor', async ({ page, request }) => {
  const user = { email: `two-factor-${Date.now()}@example.com`, password: 'e2e-password' };
  const created = await request.post('/api/v1/auth/register', {
    data: { ...user, confirmation: user.password, firstName: 'Two', lastName: 'Factor' },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const signIn = async () => {
    await page.goto('/login');
    await page.getByLabel('Email address').fill(user.email);
    await page.locator('#password').fill(user.password);
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  };

  await signIn();
  await expect(page).toHaveURL(/\/app\//);
  await page.goto('/app/profile/security/two-factor');
  await page.locator('#setupPassword').fill(user.password);
  const setup = page.waitForResponse((r) => r.url().endsWith('/2fa/setup'));
  await page.getByRole('button', { name: 'Continue' }).click();
  const { secret } = await (await setup).json();
  await page.locator('p-inputotp input').first().click();
  await page.keyboard.type(totp(secret)); // the last digit submits the form
  const code = await page.locator('app-recovery-codes li').first().innerText();

  await page.context().clearCookies();
  await signIn();
  await expect(page.getByRole('heading', { name: 'Two-factor authentication' })).toBeVisible();
  await page.getByRole('button', { name: 'Use a recovery code' }).click();
  await page.getByLabel('Recovery code').fill('aaaaa-aaaaa');
  await page.getByRole('button', { name: 'Verify' }).click();
  await expect(page.getByRole('alert')).toContainText('Invalid code');
  await page.getByLabel('Recovery code').fill(code);
  await page.getByRole('button', { name: 'Verify' }).click();
  await expect(page).toHaveURL(/\/app\//);
});

test('blocks a user, then gives the access back', async ({ page, request }) => {
  const user = { email: `blocked-${Date.now()}@example.com`, password: 'e2e-password' };
  const created = await request.post('/api/v1/auth/register', {
    data: { ...user, confirmation: user.password, firstName: 'Blocked', lastName: 'User' },
  });
  expect(created.ok(), await created.text()).toBeTruthy();
  const signIn = () => request.post('/api/v1/auth/token', { data: user });
  const { token } = await (await signIn()).json();
  const read = () => request.get('/api/v1/user/me', { headers: { Authorization: `Bearer ${token}` } });
  expect((await read()).ok()).toBeTruthy();

  await login(page);
  await page.goto('/admin/users');
  await page.getByPlaceholder(/search/i).first().fill(user.email);
  await page.getByRole('row').filter({ hasText: user.email }).click();
  await page.getByRole('button', { name: /Block user$/ }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: /Block user$/ }).click();
  await expect(page.getByText('User blocked.')).toBeVisible();
  expect((await read()).status()).toBe(401);
  expect((await signIn()).status()).toBe(403);

  await page.reload();
  await page.getByRole('button', { name: /Unblock user$/ }).click();
  await expect(page.getByText('User unblocked.')).toBeVisible();
  expect((await signIn()).ok()).toBeTruthy();
});

test('offers the single sign-on set up in the administration', async ({ page, request }) => {
  await login(page);
  await page.goto('/admin/sso');
  await control(page, 'providerName').fill('Company');
  await control(page, 'issuerUrl').fill('http://localhost:1'); // nothing answers there
  await control(page, 'clientId').fill('purch');
  await control(page, 'clientSecret').fill('e2e-secret');
  const toggle = page.getByRole('switch', { name: 'Enable single sign-on' });
  if (!(await toggle.isChecked())) await toggle.click();
  const openToAll = page.getByText('Anyone with an account at the provider can join');
  await expect(openToAll).toBeHidden();
  await page.getByRole('switch', { name: 'Create an account on first sign-in' }).click();
  await expect(openToAll).toBeVisible();
  await control(page, 'allowedRoles').fill('staff');
  await expect(openToAll).toBeHidden();
  await page.getByRole('button', { name: /Save$/ }).click();
  await expect(page.getByText('Single sign-on settings saved.')).toBeVisible();

  try {
    await page.context().clearCookies();
    await page.goto('/login');
    await page.getByRole('button', { name: /Company/ }).click();
    await expect(page.getByRole('alert')).toContainText('Single sign-on failed');
    await page.goto('/auth/callback?error=signup-disabled');
    await expect(page.getByRole('alert')).toContainText('does not create accounts');
  } finally {
    const headers = await apiSession(request);
    const data = { enabled: false, issuerUrl: 'http://localhost:1' };
    const reset = await request.put('/api/v1/admin/settings/sso', { headers, data });
    expect(reset.ok(), await reset.text()).toBeTruthy();
  }
});

test('opens the administration on an overview, where the registration can be closed', async ({ page, request }) => {
  const headers = await apiSession(request);
  try {
    await login(page);
    await page.goto('/admin');
    const nav = page.getByRole('navigation', { name: 'Administration' });
    await expect(nav.getByRole('link')).toHaveCount(7);
    await expect(nav.getByRole('link', { name: 'Overview' })).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('heading', { name: 'Recent activity' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'New users' })).toBeVisible();

    const toggle = page.getByRole('switch', { name: 'Signups' });
    await expect(toggle).toBeChecked();
    await toggle.click();
    await expect(page.getByText('Signup setting saved.')).toBeVisible();
    const refused = await request.post('/api/v1/auth/register', { data: {} });
    expect(refused.status()).toBe(403);

    for (const [link, heading] of [
      ['Users', 'Users'],
      ['Roles', 'Roles'],
      ['Permissions', 'Permissions'],
      ['Single sign-on', 'Single sign-on'],
      ['Shared references', 'Shared references'],
      ['Audit trail', 'Audit trail'],
    ]) {
      await nav.getByRole('link', { name: link }).click();
      await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible();
      await expect(nav.locator('[aria-current="page"]')).toHaveText(new RegExp(link));
    }
  } finally {
    const reopened = await request.put('/api/v1/admin/settings/signup', { headers, data: { enabled: true } });
    expect(reopened.ok(), await reopened.text()).toBeTruthy();
  }
});

test('shows administrators the history of every user', async ({ page, request }) => {
  const headers = await apiSession(request);
  const created = await request.post('/api/v1/admin/security/role', { headers, data: { name: unique('Role') } });
  const { id } = await created.json();
  await request.delete(`/api/v1/admin/security/role/${id}`, { headers });
  const missing = await request.delete(`/api/v1/admin/security/role/${id}`, { headers });
  expect(missing.ok()).toBeFalsy();

  await login(page);
  await page.goto('/admin/security/audit');
  await page.getByRole('button', { name: /History$/ }).click();
  await page.getByLabel('Search', { exact: true }).fill(id);
  await page.getByLabel('Search', { exact: true }).press('Enter');
  await expect(page.getByText('3 event(s)')).toBeVisible();
  const rows = page.getByRole('row').filter({ hasText: 'Role changed' });
  await expect(rows).toHaveCount(3);
  await expect(rows.first()).toContainText('Refused or failed'); // the newest first

  await page.locator('#evStatus').click();
  await page.getByRole('option', { name: 'Done' }).click();
  await expect(rows).toHaveCount(2);
});

test.describe(() => {
  test.use({ serviceWorkers: 'block' }); // its requests would bypass the changed answer below

  test('lets an administrator signed in with SSO add a local password', async ({ page }) => {
    await login(page);
    const { id } = await (await page.request.get('/api/v1/user/me')).json();
    const form = page.getByRole('heading', { name: 'Reset password' });

    await page.goto(`/admin/users/${id}`);
    await expect(page.getByRole('heading', { name: 'Active sessions' })).toBeVisible();
    await expect(form).toBeHidden();

    // The tests have no identity provider: only the answer about the account changes.
    await page.route('**/api/v1/user/me', async (route) => {
      const response = await route.fetch();
      await route.fulfill({ response, json: { ...(await response.json()), isSso: true } });
    });
    await page.reload();
    await expect(form).toBeVisible();
  });
});
