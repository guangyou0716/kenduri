import { test, expect, checkPage, signIn } from './fixtures';
import type { Page, Request } from '@playwright/test';

// With JS the door page uses the vendored htmx: search as you type, and the
// check-in / undo buttons swap just the household's row plus the totals.
// The page itself never navigates.

function htmxRequests(page: Page) {
  const seen: Request[] = [];
  page.on('request', (r) => {
    if (r.headers()['hx-request'] === 'true') seen.push(r);
  });
  return seen;
}

test('door page: search as you type and check in without reloading the page', async ({ page }) => {
  await signIn(page);
  await page.goto('/checkin');
  const htmx = htmxRequests(page);
  // Counts full page loads from here on (htmx's history.replaceState is a
  // same-document navigation and fires no load event).
  let loads = 0;
  page.on('load', () => loads++);
  // A marker on window survives only if the page is never reloaded.
  await page.evaluate(() => ((window as unknown as { doorMarker: string }).doorMarker = 'still here'));
  await expect(page.locator('script[src="/static/vendor/htmx-2.0.11.min.js"]')).toHaveCount(1);
  expect(await page.evaluate(() => (window as unknown as { htmx?: { version: string } }).htmx?.version)).toBe('2.0.11');

  // Typing filters the list (no Search click) and keeps the URL in step.
  const search = page.getByLabel('Name or invite code');
  await search.pressSequentially('pak lo', { delay: 30 });
  await expect(page.getByTestId('door-row')).toHaveCount(1);
  await expect(page.getByTestId('matches')).toHaveText('Showing 1 of 12 households for “pak lo”. Show everyone');
  await expect(page).toHaveURL(/\/checkin\?q=pak(\+|%20)lo$/);
  await expect(search).toBeFocused();
  // The language links follow the search on screen.
  await expect(page.getByRole('link', { name: 'Bahasa Melayu' })).toHaveAttribute('href', '/checkin?lang=ms&q=pak+lo');
  await checkPage(page, 'htmx search');

  const name = 'Keluarga Pak Long Ismail';
  const total = page.getByTestId('door-total');
  const sesi1 = page.getByTestId('door-session').filter({ hasText: 'Sesi 1' });
  await expect(sesi1.locator('td').first()).toHaveText('0');
  await page.getByLabel('People arrived for ' + name).fill('5');
  const [res] = await Promise.all([
    page.waitForResponse((r) => r.url().includes('/checkin/') && r.request().method() === 'POST'),
    page.getByRole('button', { name: 'Check in ' + name }).click(),
  ]);
  expect(res.status()).toBe(200);
  expect(res.request().headers()['hx-request']).toBe('true');
  expect(res.headers()['vary']).toContain('HX-Request');
  // The CSRF token went with the htmx post.
  expect(res.request().postData()).toMatch(/(^|&)csrf=[^&]+/);
  await expect(page.getByTestId('notice')).toHaveText('Checked in ' + name + ': 5 people.');
  await expect(page.getByTestId('arrived')).toHaveText('Arrived: 5 people');
  await expect(total).toHaveText(/^5 of \d+ expected people have arrived · 1 of 8 coming households$/);
  await expect(sesi1.locator('td').first()).toHaveText('5');
  // The polite live region (which stays in the page) carries the news.
  const live = page.locator('#door-live');
  await expect(live).toHaveAttribute('aria-live', 'polite');
  await expect(live).toContainText('Checked in ' + name + ': 5 people.');
  // Focus is back on the same button, now labelled Update.
  await expect(page.getByRole('button', { name: 'Update ' + name })).toBeFocused();
  await checkPage(page, 'htmx after check-in');

  // A refused count swaps in the row with its error (422).
  await page.getByLabel('People arrived for ' + name).fill('99');
  await page.getByRole('button', { name: 'Update ' + name }).click();
  await expect(page.getByTestId('error')).toContainText('Type a number from 0 to 6 for ' + name);
  await expect(page.getByLabel('People arrived for ' + name)).toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByRole('alert')).toHaveCount(1);
  await expect(total).toHaveText(/^5 of /);
  await expect(page.getByRole('button', { name: 'Update ' + name })).toBeFocused();
  await checkPage(page, 'htmx check-in error');

  // Undo removes the focused button; focus moves to Check in.
  await page.getByRole('button', { name: 'Undo check-in for ' + name }).click();
  await expect(page.getByTestId('notice')).toHaveText('Undid the check-in for ' + name + '.');
  await expect(total).toHaveText(/^0 of /);
  await expect(sesi1.locator('td').first()).toHaveText('0');
  await expect(page.getByRole('button', { name: 'Check in ' + name })).toBeFocused();
  await expect(page.getByRole('button', { name: /^Undo/ })).toHaveCount(0);
  await checkPage(page, 'htmx after undo');

  // Clearing the box lists everyone again.
  await search.fill('');
  await expect(page.getByTestId('door-row')).toHaveCount(12);
  await expect(page.getByTestId('matches')).toHaveCount(0);

  expect(loads, 'full page loads').toBe(0);
  expect(await page.evaluate(() => (window as unknown as { doorMarker?: string }).doorMarker)).toBe('still here');
  expect(htmx.length).toBeGreaterThanOrEqual(4);
});

test.describe('signed out in another tab', () => {
  // The stale post answers 403 on purpose (Chromium logs it).
  test.use({ allowedStatuses: [403, 409, 422] });

  test('door page: an htmx post after signing out goes to the sign-in page', async ({ page }) => {
    await signIn(page);
    await page.goto('/checkin?q=pak+long');
    // Sign out in another tab of the same browser: the session cookie is gone.
    const other = await page.context().newPage();
    await other.goto('/checkin');
    await other.getByRole('button', { name: 'Sign out' }).click();
    await expect(other).toHaveURL(/\/login$/);
    await other.close();
    await page.getByRole('button', { name: 'Check in Keluarga Pak Long Ismail' }).click();
    // 403 + HX-Refresh: htmx reloads, and the reload lands on sign-in.
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByLabel('Host password')).toBeVisible();
  });
});
