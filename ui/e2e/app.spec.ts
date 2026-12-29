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
