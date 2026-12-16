import { test, expect, checkPage, signIn } from './fixtures';

// Seeded Sesi 1 has 20 places and 18 already taken, so 2 are left.
test('guest replies from their link; a full session is refused and the form keeps the input', async ({ page, server }) => {
  await page.goto(server.linkFor('Keluarga Cikgu Salmah'));
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(page.getByText('Invitation for')).toBeVisible();
  await checkPage(page, 'guest form');

  await page.getByLabel(/Sesi 1/).check();
  await page.locator('#pax').selectOption('3');
  await page.locator('#note').fill('Satu kerusi roda');
  await page.getByRole('button', { name: 'Send my reply' }).click();
  await expect(page.getByRole('alert')).toContainText('not have enough places');
  await expect(page.locator('#note')).toHaveValue('Satu kerusi roda');
  await expect(page.getByLabel(/Sesi 1/)).toBeChecked();
  await checkPage(page, 'guest form error');

  await page.locator('#pax').selectOption('2');
  await page.getByRole('button', { name: 'Send my reply' }).click();
  await expect(page).toHaveURL(/\?saved=1(&lang=en)?$/);
  await expect(page.getByRole('status')).toBeVisible();
  await expect(page.getByTestId('current')).toContainText('2 people, Sesi 1');
  await checkPage(page, 'guest saved');

  // The host dashboard now shows Sesi 1 as full.
  await signIn(page);
  const sesi1 = page.locator('tr', { hasText: 'Sesi 1' });
  await expect(sesi1).toContainText('20 / 20');
  await expect(sesi1).toContainText('Full');
  await checkPage(page, 'dashboard after reply');
});

test('guest can say they are not coming', async ({ page, server }) => {
  await page.goto(server.linkFor('Surau committee'));
  await page.getByLabel('Sorry, we cannot come').check();
  await page.getByRole('button', { name: 'Send my reply' }).click();
  await expect(page).toHaveURL(/\?saved=1(&lang=en)?$/);
  await expect(page.getByTestId('current')).toContainText('not coming');
  await checkPage(page, 'guest declined');
});

test('an unknown invite code answers 404', async ({ request }) => {
  const res = await request.get('/i/NOSUCHCODE');
  expect(res.status()).toBe(404);
});
