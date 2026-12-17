import { test, expect, checkPage, signIn } from './fixtures';

// Seed: "Tan family (office)" is coming (Sesi 2, 3 people); "Puan Devi & Mr
// Kumar" said no. No household has a table yet.
test('host assigns a table; the coming guest and the door page show it', async ({ page, server }) => {
  await signIn(page);
  await page.goto('/households');
  await page.getByRole('link', { name: 'Edit Tan family (office)' }).click();
  const table = page.getByLabel('Table name or number (optional)');
  await expect(table).toHaveValue('');
  await checkPage(page, 'edit page with table form');

  // Too long (past the browser's maxlength): refused, typed text kept, error announced.
  await table.evaluate((e) => e.removeAttribute('maxlength'));
  await table.fill('Meja keluarga pengantin');
  await page.getByRole('button', { name: 'Save table' }).click();
  await expect(page.getByTestId('table-error')).toHaveText(
    'The table is too long (20 characters at most) or has characters that are not allowed.',
  );
  await expect(table).toHaveValue('Meja keluarga pengantin');
  await expect(table).toHaveAttribute('aria-invalid', 'true');
  await checkPage(page, 'table error');

  await table.fill('  T5 ');
  await page.getByRole('button', { name: 'Save table' }).click();
  await expect(page).toHaveURL(/\/edit\?table=saved#table$/);
  await expect(page.getByRole('status').filter({ hasText: 'Table saved.' })).toBeVisible();
  await expect(table).toHaveValue('T5');
  await checkPage(page, 'table saved');

  // The guest's page.
  await page.goto(server.linkFor('Tan family (office)'));
  await expect(page.getByTestId('table')).toHaveText('Your table: T5');
  await checkPage(page, 'guest page with table');

  // The door page, before and after an htmx check-in.
  await page.goto('/checkin');
  const row = page.getByTestId('door-row').filter({ hasText: 'Tan family (office)' });
  await expect(row.getByTestId('door-table')).toHaveText('Table T5');
  await expect(page.getByTestId('door-table')).toHaveCount(1);
  await checkPage(page, 'door page with table');
  await row.getByRole('button', { name: 'Check in Tan family (office)' }).click();
  await expect(row.getByTestId('arrived')).toContainText('3');
  await expect(row.getByTestId('door-table')).toHaveText('Table T5');
  await checkPage(page, 'door page after check-in');
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });
  test('host sets a table in Chinese; a guest who said no does not see it', async ({ page, server }) => {
    await signIn(page);
    await page.goto('/households');
    await page.getByRole('link', { name: 'Edit Puan Devi & Mr Kumar' }).click();
    await page.goto(page.url() + '?lang=zh');
    await page.getByLabel('桌名或桌号（可选）').fill('VIP 1');
    await page.getByRole('button', { name: '保存桌号' }).click();
    await expect(page).toHaveURL(/\/edit\?table=saved#table$/);
    await expect(page.getByTestId('table-notice')).toHaveText('桌号已保存。');
    await expect(page.getByLabel('桌名或桌号（可选）')).toHaveValue('VIP 1');

    await page.goto('/checkin?lang=zh');
    const row = page.getByTestId('door-row').filter({ hasText: 'Puan Devi & Mr Kumar' });
    await expect(row.getByTestId('door-table')).toHaveText('桌号 VIP 1');

    await page.goto(server.linkFor('Puan Devi & Mr Kumar'));
    await expect(page.getByTestId('current')).toBeVisible();
    await expect(page.getByTestId('table')).toHaveCount(0);
  });
});
