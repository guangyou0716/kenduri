import { test, expect, checkPage, signIn } from './fixtures';

// Seed: "Tan family (office)" is coming to Sesi 2 with 3 people, 1 vegetarian.
// Before: vegetarian 0/1/0 = 1, no beef 2/0/0 = 2 (Sesi 1/2/3 = total).
test('host corrects a household\'s dietary numbers from the dietary page', async ({ page }) => {
  await signIn(page);
  await page.goto('/dietary');
  await page.getByRole('link', { name: 'Edit dietary needs Tan family (office)' }).click();
  await expect(page).toHaveURL(/\/households\/\d+\/edit#diet$/);
  const group = page.getByRole('group', { name: 'How many of the 3 people coming need each?' });
  await expect(group).toBeVisible();
  await expect(group.getByLabel('Vegetarian')).toHaveValue('1');
  await checkPage(page, 'edit page with dietary needs');

  // Too many people for a need: refused, typed value kept, error announced.
  await group.getByLabel('No beef').fill('4');
  await page.getByRole('button', { name: 'Save dietary needs' }).click();
  await expect(page.getByTestId('diet-error')).toHaveText('Dietary numbers must be between 0 and the number of people coming.');
  await expect(group.getByLabel('No beef')).toHaveValue('4');
  await expect(group.getByLabel('Vegetarian')).toHaveValue('1');
  await checkPage(page, 'dietary edit error');

  await group.getByLabel('Vegetarian').fill('');
  await group.getByLabel('No beef').fill('3');
  await group.getByLabel('Other dietary needs').fill('1 gluten-free');
  await page.getByRole('button', { name: 'Save dietary needs' }).click();
  await expect(page).toHaveURL(/\/edit\?diet=saved#diet$/);
  await expect(page.getByRole('status').filter({ hasText: 'Dietary needs saved.' })).toBeVisible();
  await expect(group.getByLabel('Vegetarian')).toHaveValue('');
  await expect(group.getByLabel('No beef')).toHaveValue('3');
  await expect(group.getByLabel('Other dietary needs')).toHaveValue('1 gluten-free');
  await checkPage(page, 'dietary edit saved');

  await page.goto('/dietary');
  const cells = (testid: string) => page.getByTestId(testid).locator('td');
  await expect(cells('diet-vegetarian')).toHaveText(['0', '0', '0', '0']);
  await expect(cells('diet-no_beef')).toHaveText(['2', '3', '0', '5']);
  const tan = page.getByTestId('diet-household').filter({ hasText: 'Tan family (office)' });
  await expect(tan).toContainText('No beef: 3');
  await expect(tan).toContainText('Other: 1 gluten-free');
  await checkPage(page, 'dietary summary with edit links');
});

test('a household that is not coming has no dietary form', async ({ page }) => {
  await signIn(page);
  await page.goto('/households');
  await page.getByRole('link', { name: 'Edit Puan Devi & Mr Kumar' }).click();
  await expect(page.getByTestId('diet-notcoming')).toContainText('only be set for a household that is coming');
  await expect(page.getByRole('button', { name: 'Save dietary needs' })).toHaveCount(0);
  await checkPage(page, 'edit page, declined household');
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });
  test('host edits dietary numbers in BM with a plain form', async ({ page }) => {
    await signIn(page);
    await page.goto('/dietary?lang=ms');
    await page.getByRole('link', { name: 'Sunting keperluan pemakanan Jiran Taman Sentosa' }).click();
    await page.getByLabel('Alahan kacang').fill('2');
    await page.getByRole('button', { name: 'Simpan keperluan pemakanan' }).click();
    await expect(page).toHaveURL(/\/edit\?diet=saved#diet$/);
    await expect(page.getByTestId('diet-notice')).toHaveText('Keperluan pemakanan telah disimpan.');
    await expect(page.getByLabel('Alahan kacang')).toHaveValue('2');
    await page.goto('/dietary');
    await expect(page.getByTestId('diet-nut_allergy').locator('td')).toHaveText(['0', '0', '2', '2']);
  });
});
