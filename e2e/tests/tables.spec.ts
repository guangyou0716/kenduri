import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { test, expect, checkPage, signIn } from './fixtures';

// Seed: 8 households are coming; "Tan family (office)" is coming (Sesi 2,
// 3 people); "Puan Devi & Mr Kumar" said no. No household has a table yet.
// A table's heading uses the spelling of its first household in list order.
async function setTable(page: Page, name: string, label: string, ui = { label: 'Table name or number (optional)', save: 'Save table' }) {
  await page.goto('/households');
  await page.getByRole('link', { name: 'Edit ' + name, exact: true }).click();
  await page.getByLabel(ui.label).fill(label);
  await page.getByRole('button', { name: ui.save }).click();
  await expect(page).toHaveURL(/\/edit\?table=saved#table$/);
}

test('host sees households per table, finds a table at the door and gets it in the CSV', async ({ page }) => {
  await signIn(page);
  await page.getByRole('link', { name: 'Tables', exact: true }).click();
  await expect(page).toHaveURL(/\/tables$/);
  await expect(page.getByTestId('tables-none')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Coming without a table (8)' })).toBeVisible();
  await checkPage(page, 'tables page, no tables yet');

  await setTable(page, 'Tan family (office)', 't2');
  await setTable(page, 'Puan Devi & Mr Kumar', 'T2');
  await setTable(page, 'Keluarga Tok Wan', 'T10');

  await page.goto('/tables');
  const headings = page.locator('section[data-testid="table-group"] h2');
  await expect(headings).toHaveText(['Table T2', 'Table T10']);
  const t2 = page.getByRole('region', { name: 'Table T2' });
  await expect(t2.getByTestId('table-household')).toHaveCount(2);
  await expect(t2.getByTestId('table-counts')).toHaveText('Households: 2 (coming: 1) · expected: 3 · arrived: 0');
  await expect(t2.getByTestId('table-household').filter({ hasText: 'Puan Devi & Mr Kumar' })).toContainText('Said not coming');
  await expect(page.getByRole('heading', { name: 'Coming without a table (6)' })).toBeVisible();
  await checkPage(page, 'tables page');

  // The door: typing a table label finds its households (htmx search).
  await page.goto('/checkin');
  await page.getByLabel('Name or invite code').fill('t2');
  const rows = page.getByTestId('door-row');
  await expect(rows).toHaveCount(2);
  await expect(page).toHaveURL(/\/checkin\?q=t2$/);
  await checkPage(page, 'door search by table');
  await rows.filter({ hasText: 'Tan family (office)' }).getByRole('button', { name: 'Check in Tan family (office)' }).click();
  await expect(rows.filter({ hasText: 'Tan family (office)' }).getByTestId('arrived')).toContainText('3');

  await page.goto('/tables');
  await expect(t2.getByTestId('table-counts')).toHaveText('Households: 2 (coming: 1) · expected: 3 · arrived: 3');

  // The edit link goes to the household's table form.
  await t2.getByRole('link', { name: 'Edit Tan family (office)' }).click();
  await expect(page).toHaveURL(/\/households\/\d+\/edit#table$/);

  await page.goto('/households');
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('csv').click()]);
  const csv = readFileSync(await download.path(), 'utf8');
  expect(csv.startsWith('\ufeffhousehold,side,invited_pax,status,attending_pax,session,session_time,table,note,replied_at_myt')).toBe(true);
  expect(csv).toContain('Tan family (office),bride,3,attending,3,Sesi 2,13:00-15:00,t2,');

  // Chinese page passes the same checks (longer and wider text).
  await page.goto('/tables?lang=zh');
  await expect(page.getByRole('heading', { name: '出席但未安排桌号（6）' })).toBeVisible();
  await checkPage(page, 'ZH tables page');
});

test('host gives tables a seat count and sees how full each is', async ({ page }) => {
  await signIn(page);
  await setTable(page, 'Tan family (office)', 'T1'); // 3 people coming
  await setTable(page, 'Keluarga Tok Wan', 'T2');
  await page.goto('/tables');
  const t1 = page.getByRole('region', { name: 'Table T1' });
  await expect(t1.getByTestId('table-fullness')).toHaveCount(0);

  // Exactly full.
  await t1.getByLabel('Seats at this table').fill('3');
  await t1.getByRole('button', { name: 'Save seats Table T1' }).click();
  await expect(page).toHaveURL(/\/tables\?seats=saved$/);
  await expect(page.getByTestId('seats-notice')).toHaveText('Seats saved.');
  await expect(t1.getByTestId('table-fullness')).toHaveText('3 seats · full');
  await expect(t1.getByLabel('Seats at this table')).toHaveValue('3');

  // Too few seats.
  await t1.getByLabel('Seats at this table').fill('2');
  await t1.getByRole('button', { name: 'Save seats Table T1' }).click();
  await expect(t1.getByTestId('table-fullness')).toHaveText('2 seats · 1 more people than seats');
  await expect(page.getByTestId('seats-summary')).toHaveText('Seats at tables with a count: 2 · tables with too many people: 1');
  await checkPage(page, 'tables page with seat counts');

  // A refused count stays at that table with the error.
  await t1.getByLabel('Seats at this table').fill('99');
  await t1.getByRole('button', { name: 'Save seats Table T1' }).click();
  await expect(t1.getByRole('alert')).toHaveText('Seats must be a whole number from 1 to 50 (or empty).');
  await expect(t1.getByLabel('Seats at this table')).toHaveAttribute('aria-invalid', 'true');
  await expect(t1.getByLabel('Seats at this table')).toHaveValue('99');
  await expect(t1.getByTestId('table-fullness')).toHaveText('2 seats · 1 more people than seats');
  await checkPage(page, 'tables page, refused seat count');

  // Chinese page.
  await page.goto('/tables?lang=zh');
  await expect(page.getByRole('region', { name: '桌号 T1' }).getByTestId('table-fullness')).toHaveText('2 个座位 · 超出 1 人');
  await checkPage(page, 'ZH tables page with seat counts');
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });
  test('table list and door search by table in Malay', async ({ page }) => {
    await signIn(page);
    await setTable(page, 'Tan family (office)', 'Meja 3');
    await page.goto('/tables?lang=ms');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Meja');
    const t = page.getByRole('region', { name: 'Meja Meja 3' });
    await expect(t.getByTestId('table-counts')).toHaveText('Keluarga: 1 (hadir: 1) · dijangka: 3 · tiba: 0');
    await expect(page.getByRole('heading', { name: 'Hadir tanpa meja (7)' })).toBeVisible();

    await page.goto('/checkin?lang=ms');
    await page.getByLabel('Nama atau kod jemputan').fill('meja 3');
    await page.getByRole('button', { name: 'Cari' }).click();
    await expect(page).toHaveURL(/q=meja\+3/);
    await expect(page.getByTestId('door-row')).toHaveCount(1);
    await expect(page.getByTestId('door-row')).toContainText('Tan family (office)');

    // Seats save without JavaScript too.
    await page.goto('/tables?lang=ms');
    await t.getByLabel('Tempat duduk di meja ini').fill('10');
    await t.getByRole('button', { name: 'Simpan tempat duduk Meja Meja 3' }).click();
    await expect(page.getByTestId('seats-notice')).toHaveText('Tempat duduk telah disimpan.');
    await expect(t.getByTestId('table-fullness')).toHaveText('10 tempat duduk · 7 kosong');
  });
});
