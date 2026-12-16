import { test, expect, checkPage, signIn } from './fixtures';

test('host adds an invitation, shares it on WhatsApp and downloads the CSV', async ({ page, server }) => {
  await signIn(page);
  await page.getByRole('link', { name: 'Guests' }).click();
  await expect(page).toHaveURL(/\/households$/);
  const rows = page.getByTestId('guest');
  await expect(rows).toHaveCount(12);
  await checkPage(page, 'guest list');

  const wa = await page.getByRole('link', { name: /Share on WhatsApp/ }).first().getAttribute('href');
  expect(wa).toMatch(/^https:\/\/wa\.me\/\?text=Salam%20%26%20hi%20/);
  expect(decodeURIComponent(wa!.split('text=')[1])).toContain(server.url + '/i/');

  await page.getByLabel('Household name').fill('');
  await page.getByRole('button', { name: /Add/ }).click();
  await expect(page.getByRole('alert').first()).toBeVisible();
  await checkPage(page, 'add error');

  await page.getByLabel('Household name').fill('Keluarga Ujian E2E');
  await page.getByLabel('Up to how many people').fill('3');
  await page.getByRole('button', { name: /Add/ }).click();
  await expect(page.getByText('Added Keluarga Ujian E2E')).toBeVisible();
  await expect(rows).toHaveCount(13);
  await checkPage(page, 'after add');

  const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('link', { name: /CSV/ }).first().click()]);
  expect(download.suggestedFilename()).toMatch(/^kenduri-guests-\d{4}-\d{2}-\d{2}\.csv$/);
});

test('host edits an invitation, then removes it only after ticking the box', async ({ page }) => {
  await signIn(page);
  await page.goto('/households');
  const rows = page.getByTestId('guest');
  await expect(rows).toHaveCount(12);
  const name = 'Tan family (office)';

  await page.getByRole('link', { name: 'Edit ' + name, exact: true }).click();
  await expect(page).toHaveURL(/\/households\/\d+\/edit$/);
  await expect(page.getByLabel('Household name')).toHaveValue(name);
  await checkPage(page, 'edit form');

  await page.getByLabel('Household name').fill(name + ' (edited)');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByTestId('notice')).toContainText('Saved changes to ' + name + ' (edited).');
  await expect(page.locator('[data-testid=guest] strong', { hasText: name + ' (edited)' })).toHaveCount(1);

  await page.getByRole('link', { name: 'Edit ' + name + ' (edited)' }).click();
  await page.getByRole('button', { name: 'Remove invitation' }).click();
  await expect(page.getByTestId('remove-error')).toBeVisible();
  await checkPage(page, 'remove needs tick');

  await page.getByLabel('Yes, remove ' + name + ' (edited)').check();
  await page.getByRole('button', { name: 'Remove invitation' }).click();
  await expect(page).toHaveURL(/\/households\?removed=1$/);
  await expect(page.getByTestId('notice')).toHaveText('Invitation removed.');
  await expect(rows).toHaveCount(11);
  await checkPage(page, 'after remove');
});
