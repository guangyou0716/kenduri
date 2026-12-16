import path from 'node:path';
import { test, expect, checkPage, signIn } from './fixtures';

const DATA = path.join(__dirname, '..', 'data');

test('host imports invitations from CSV: errors, preview with skipped rows, confirm, re-import skips all', async ({ page }) => {
  await signIn(page);
  await page.goto('/households');
  const rows = page.getByTestId('guest');
  await expect(rows).toHaveCount(12);
  await page.getByTestId('import').click();
  await expect(page).toHaveURL(/\/households\/import$/);
  await checkPage(page, 'import upload');

  await page.getByRole('button', { name: 'Preview import' }).click();
  await expect(page.getByTestId('error')).toContainText('Choose a CSV file first.');
  await checkPage(page, 'import no file');

  await page.getByLabel('CSV file').setInputFiles(path.join(DATA, 'import-bad.csv'));
  await page.getByRole('button', { name: 'Preview import' }).click();
  await expect(page.getByTestId('error')).toContainText('household, side and invited_pax');

  // import-good.csv: 3 valid rows, plus a duplicate, a formula-looking name and a bad pax.
  await page.getByLabel('CSV file').setInputFiles(path.join(DATA, 'import-good.csv'));
  await page.getByRole('button', { name: 'Preview import' }).click();
  await expect(page.getByTestId('summary')).toHaveText('3 invitations ready to import · 3 rows will be skipped.');
  await expect(page.getByTestId('problem')).toHaveCount(3);
  await checkPage(page, 'import preview');

  await page.getByRole('button', { name: 'Import 3 invitations' }).click();
  await expect(page).toHaveURL(/\/households\?imported=3$/);
  await expect(page.getByTestId('notice')).toHaveText('Imported 3 invitations. Send each household their link below.');
  await expect(rows).toHaveCount(15);
  await expect(page.locator('[data-testid=guest] strong', { hasText: 'Keluarga Encik Contoh' })).toHaveCount(1);
  await checkPage(page, 'after import');

  // The same file again: every row is now a duplicate.
  await page.getByTestId('import').click();
  await page.getByLabel('CSV file').setInputFiles(path.join(DATA, 'import-good.csv'));
  await page.getByRole('button', { name: 'Preview import' }).click();
  await expect(page.getByTestId('summary')).toHaveText('0 invitations ready to import · 6 rows will be skipped.');
  await checkPage(page, 'import preview all skipped');
  await page.goto('/households');
  await expect(rows).toHaveCount(15);
});
