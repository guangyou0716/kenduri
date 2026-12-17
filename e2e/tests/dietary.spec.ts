import { readFileSync } from 'node:fs';
import { test, expect, checkPage, signIn } from './fixtures';

// Seed totals before these tests: Sesi 2 has 15 people coming with
// 1 vegetarian; 1 nut allergy and 1 household with other needs (Sesi 3).
test('guest enters dietary needs, the host sees the totals and downloads the caterer CSV', async ({ page, server }) => {
  await page.goto(server.linkFor('Keluarga Cikgu Salmah'));
  await expect(page.getByRole('group', { name: 'Dietary needs (optional)' })).toBeVisible();
  await checkPage(page, 'guest form with dietary needs');

  await page.getByLabel(/Sesi 2/).check();
  await page.locator('#pax').selectOption('3');
  await page.getByLabel('Vegetarian').fill('2');
  await page.getByLabel('Nut allergy').fill('1');
  await page.getByLabel('Other dietary needs').fill('1 no chilli');
  await page.getByRole('button', { name: 'Send my reply' }).click();
  await expect(page).toHaveURL(/\?saved=1(&lang=en)?$/);
  await expect(page.getByLabel('Vegetarian')).toHaveValue('2');
  await expect(page.getByLabel('Nut allergy')).toHaveValue('1');
  await expect(page.getByLabel('No beef')).toHaveValue('');
  await expect(page.getByLabel('Other dietary needs')).toHaveValue('1 no chilli');
  await checkPage(page, 'guest saved with dietary needs');

  await signIn(page);
  await page.getByRole('navigation', { name: 'Host' }).getByRole('link', { name: 'Dietary' }).click();
  await expect(page).toHaveURL(/\/dietary$/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Dietary summary');
  const cells = (testid: string) => page.getByTestId(testid).locator('td');
  await expect(cells('diet-pax')).toHaveText(['18', '18', '4', '40']);
  await expect(cells('diet-vegetarian')).toHaveText(['0', '3', '0', '3']);
  await expect(cells('diet-nut_allergy')).toHaveText(['0', '1', '1', '2']);
  await expect(cells('diet-others')).toHaveText(['0', '1', '1', '2']);
  const salmah = page.getByTestId('diet-household').filter({ hasText: 'Keluarga Cikgu Salmah' });
  await expect(salmah).toContainText('Vegetarian: 2');
  await expect(salmah).toContainText('Nut allergy: 1');
  await expect(salmah).toContainText('Other: 1 no chilli');
  await checkPage(page, 'dietary summary');

  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('diet-csv').click()]);
  expect(download.suggestedFilename()).toMatch(/^kenduri-dietary-\d{4}-\d{2}-\d{2}\.csv$/);
  const csv = readFileSync(await download.path(), 'utf8');
  expect(csv.startsWith('\ufeffhousehold,side,session,session_time,attending_pax,vegetarian,no_beef,no_seafood,nut_allergy,other_dietary,note')).toBe(true);
  expect(csv).toContain('Keluarga Cikgu Salmah,bride,Sesi 2,13:00-15:00,3,2,0,0,1,1 no chilli,');
});

test('too many people for a dietary need is refused and the form keeps the input', async ({ page, server }) => {
  await page.goto(server.linkFor('Keluarga Cikgu Salmah') + '?lang=ms');
  await page.getByLabel(/Sesi 2/).check();
  await page.locator('#pax').selectOption('2');
  await page.getByLabel('Tidak makan daging lembu').fill('3');
  await page.getByRole('button', { name: 'Hantar jawapan' }).click();
  await expect(page.getByRole('alert')).toContainText('Bilangan keperluan pemakanan mesti antara 0');
  await expect(page.getByLabel('Tidak makan daging lembu')).toHaveValue('3');
  await checkPage(page, 'guest dietary error (BM)');
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });
  test('dietary needs are saved and counted with plain forms', async ({ page, server }) => {
    await page.goto(server.linkFor('Surau committee'));
    await page.getByLabel(/Sesi 3/).check();
    await page.locator('#pax').selectOption('2');
    await page.getByLabel('Seafood or shellfish allergy').fill('2');
    await page.getByRole('button', { name: 'Send my reply' }).click();
    await expect(page).toHaveURL(/\?saved=1(&lang=en)?$/);
    await signIn(page);
    await page.goto('/dietary?lang=zh');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('饮食汇总');
    await expect(page.getByTestId('diet-no_seafood').locator('td')).toHaveText(['0', '1', '2', '3']);
  });
});
