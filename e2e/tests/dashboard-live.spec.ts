import { test, expect, checkPage, signIn } from './fixtures';
import type { Browser, Page, Response } from '@playwright/test';

// The host dashboard polls for fresh totals with htmx (GET / with
// HX-Request and the ETag of what is on screen). Unchanged totals answer
// 304 and nothing is swapped or announced; a reply or a check-in made
// anywhere else shows up without the host touching the page. The server
// polls every second here (production default: 15 s).
test.use({ serverArgs: ['-live-every', '1s'] });

function polls(page: Page) {
  const seen: Response[] = [];
  page.on('response', (r) => {
    if (r.request().headers()['hx-request'] === 'true' && new URL(r.url()).pathname === '/') seen.push(r);
  });
  return seen;
}

async function otherContext(browser: Browser, baseURL: string) {
  const ctx = await browser.newContext({ baseURL });
  return { ctx, page: await ctx.newPage() };
}

test('dashboard totals follow a guest reply and a door check-in without reloading', async ({ page, browser, server }) => {
  await signIn(page);
  const seen = polls(page);
  let loads = 0;
  page.on('load', () => loads++);
  await page.evaluate(() => ((window as unknown as { dashMarker: string }).dashMarker = 'still here'));
  const attending = page.getByTestId('attending');
  const arrived = page.getByTestId('arrived');
  const sesi1 = page.getByTestId('session').filter({ hasText: 'Sesi 1' });
  const announce = page.locator('#dash-announce');
  await expect(attending).toHaveText('37 pax');
  await expect(arrived).toHaveText('0 pax');
  await expect(sesi1).toContainText('18 / 20');
  await expect(announce).toHaveAttribute('aria-live', 'polite');
  await checkPage(page, 'live dashboard');

  // Nothing changed: the polls answer 304, the polled element is never
  // replaced and the live region stays silent.
  await page.evaluate(() => ((document.getElementById('dash-live') as unknown as { mark: number }).mark = 1));
  await expect.poll(() => seen.filter((r) => r.status() === 304).length, { timeout: 8_000 }).toBeGreaterThanOrEqual(2);
  expect(seen.every((r) => r.status() === 304)).toBe(true);
  const first = seen[0];
  expect(first.request().headers()['if-none-match']).toMatch(/^"[A-Za-z0-9_-]{16}"$/);
  expect(first.headers()['vary']).toContain('HX-Request');
  expect(await page.evaluate(() => (document.getElementById('dash-live') as unknown as { mark?: number }).mark)).toBe(1);
  await expect(announce).toHaveText('');

  // A guest replies on their own phone: Sesi 1 fills up on the dashboard.
  const guest = await otherContext(browser, server.url);
  await guest.page.goto(server.linkFor('Keluarga Cikgu Salmah'));
  await guest.page.getByLabel(/Sesi 1/).check();
  await guest.page.locator('#pax').selectOption('2');
  await guest.page.getByRole('button', { name: 'Send my reply' }).click();
  await expect(guest.page).toHaveURL(/\?saved=1/);
  await guest.ctx.close();

  await expect(sesi1).toContainText('20 / 20');
  await expect(sesi1).toContainText('Full');
  await expect(attending).toHaveText('39 pax');
  await expect(page.getByRole('heading', { name: 'Not replied yet (2)' })).toBeVisible();
  await expect(page.locator('ul.waiting')).not.toContainText('Keluarga Cikgu Salmah');
  await expect(announce).toHaveText('Headcount updated. Attending: 39 pax. Arrived: 0 pax. Not replied yet: 2.');
  expect(await page.evaluate(() => (document.getElementById('dash-live') as unknown as { mark?: number }).mark)).toBeUndefined();
  await checkPage(page, 'live dashboard after a reply');

  // A helper checks a family in at the door on another phone.
  const door = await otherContext(browser, server.url);
  await signIn(door.page);
  await door.page.goto('/checkin');
  const name = 'Keluarga Pak Long Ismail';
  await door.page.getByLabel('People arrived for ' + name).fill('5');
  await door.page.getByRole('button', { name: 'Check in ' + name }).click();
  await expect(door.page.getByTestId('notice')).toHaveText('Checked in ' + name + ': 5 people.');
  await door.ctx.close();

  await expect(arrived).toHaveText('5 pax');
  await expect(announce).toHaveText('Headcount updated. Attending: 39 pax. Arrived: 5 pax. Not replied yet: 2.');

  // Quiet again afterwards: the next polls are 304s and the text stays.
  const before = seen.length;
  await page.evaluate(() => ((document.getElementById('dash-live') as unknown as { mark: number }).mark = 2));
  await expect.poll(() => seen.slice(before).filter((r) => r.status() === 304).length, { timeout: 8_000 }).toBeGreaterThanOrEqual(2);
  expect(seen.slice(before).every((r) => r.status() === 304)).toBe(true);
  expect(await page.evaluate(() => (document.getElementById('dash-live') as unknown as { mark?: number }).mark)).toBe(2);

  // Never a page load; the window marker survived.
  expect(loads).toBe(0);
  expect(await page.evaluate(() => (window as unknown as { dashMarker?: string }).dashMarker)).toBe('still here');
  await expect(page).toHaveURL(/\/$/);
  await checkPage(page, 'live dashboard after a check-in');
});

test('signing out in another tab sends the polling dashboard to the sign-in page', async ({ page, context }) => {
  await signIn(page);
  await expect(page.getByTestId('attending')).toHaveText('37 pax');
  const other = await context.newPage();
  await other.goto('/');
  await other.getByRole('button', { name: 'Sign out' }).click();
  await expect(other).toHaveURL(/\/login$/);
  // The next poll answers HX-Redirect; the sign-in page is never swapped
  // into the totals.
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByLabel('Host password')).toBeVisible();
  await expect(page.locator('#dash-live')).toHaveCount(0);
  await checkPage(page, 'sign-in after poll');
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });
  test('the dashboard is a plain page with the same totals', async ({ page }) => {
    await signIn(page);
    await expect(page.getByTestId('attending')).toHaveText('37 pax');
    await expect(page.getByTestId('arrived')).toHaveText('0 pax');
    await expect(page.getByTestId('session').filter({ hasText: 'Sesi 1' })).toContainText('18 / 20');
    await expect(page.locator('#dash-announce')).toHaveText('');
  });
});
