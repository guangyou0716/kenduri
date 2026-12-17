import path from 'node:path';
import type { Page } from '@playwright/test';
import { test, expect, checkPage, signIn } from './fixtures';

// Regenerates the README screenshots in docs/ from the real server and the
// made-up seed data. Skipped in normal runs and in CI; run it on purpose:
//
//   cd e2e && KENDURI_SHOTS=1 npx playwright test readme-shots
//
// Each shot is taken only after the page passes the usual checks (axe, no
// horizontal scroll, touch targets), and the fixture fails the run on any
// console error, so a screenshot never shows a broken page.
test.skip(!process.env.KENDURI_SHOTS, 'set KENDURI_SHOTS=1 to regenerate docs/*.png');

const docs = path.join(__dirname, '..', '..', 'docs');

// fullPage shows the whole page; maxHeight cuts a long phone page so it stays
// readable in a README table.
async function shot(page: Page, file: string, fullPage = true, maxHeight?: number) {
  await checkPage(page, file);
  // caret: 'initial' because hiding the caret makes Playwright add an inline
  // <style>, which the app's strict CSP (style-src 'self') rightly blocks and
  // logs as a console error. The blur keeps a text cursor out of the image.
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  const width = page.viewportSize()!.width;
  const clip = maxHeight ? { x: 0, y: 0, width, height: maxHeight } : undefined;
  await page.screenshot({ path: path.join(docs, file), fullPage, clip, caret: 'initial' });
}

async function setTable(page: Page, name: string, label: string) {
  await page.goto('/households');
  await page.getByRole('link', { name: 'Edit ' + name, exact: true }).click();
  await page.getByLabel('Table name or number (optional)').fill(label);
  await page.getByRole('button', { name: 'Save table' }).click();
  await expect(page).toHaveURL(/\/edit\?table=saved#table$/);
}

async function setSeats(page: Page, label: string, seats: string) {
  const t = page.getByRole('region', { name: 'Table ' + label });
  await t.getByLabel('Seats at this table').fill(seats);
  await t.getByRole('button', { name: 'Save seats Table ' + label }).click();
  await expect(t.getByTestId('table-fullness')).toBeVisible();
}

// The host has planned tables and counted the seats at each; the dashboard
// shot also checks in the first households at the door.
async function planTables(page: Page) {
  await signIn(page);
  await setTable(page, 'Keluarga Pak Long Ismail', 'T1');
  await setTable(page, 'Tan family (office)', 'T1');
  await setTable(page, 'Keluarga Tok Wan', 'T2');
  await setTable(page, 'Rakan sekolah Hakim', 'T3');
  await setTable(page, 'Lim & Wong (badminton)', 'T3');
  await page.goto('/tables');
  await setSeats(page, 'T1', '10');
  await setSeats(page, 'T2', '8');
  await setSeats(page, 'T3', '5');
}

async function checkIn(page: Page, name: string) {
  await page.goto('/checkin');
  await page.getByLabel('Name or invite code').fill(name);
  const row = page.getByTestId('door-row').filter({ hasText: name });
  await expect(row).toHaveCount(1);
  await row.getByRole('button', { name: 'Check in ' + name }).click();
  await expect(row.getByTestId('arrived')).toBeVisible();
}

test('desktop: host dashboard with arrivals', async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop-1280', 'desktop shot');
  await planTables(page);
  await checkIn(page, 'Keluarga Pak Long Ismail');
  await checkIn(page, 'Tan family (office)');
  await page.goto('/');
  await shot(page, 'dashboard.png');
});

test('phone: tables, dietary summary and the door', async ({ page }, info) => {
  test.skip(info.project.name !== 'phone-390', 'phone shots');
  await planTables(page);

  await page.goto('/tables');
  await expect(page.getByTestId('seats-summary')).toBeVisible();
  await shot(page, 'tables-mobile.png', true, 1700);

  await page.goto('/dietary');
  await shot(page, 'dietary-mobile.png', true, 1400);

  await page.goto('/checkin');
  await page.getByLabel('Name or invite code').fill('T1');
  await expect(page.getByTestId('door-row')).toHaveCount(2);
  await shot(page, 'checkin-mobile.png', false);

  const name = 'Keluarga Pak Long Ismail';
  await page.getByRole('button', { name: 'Check in ' + name }).click();
  await expect(page.getByTestId('door-row').filter({ hasText: name }).getByTestId('arrived')).toBeVisible();
  await shot(page, 'checkin-done-mobile.png', false);
});
