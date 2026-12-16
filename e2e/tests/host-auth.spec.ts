import { test, expect, checkPage, PASSWORD } from './fixtures';

test('host pages need sign-in; wrong password is refused; sign-out closes the dashboard', async ({ page }) => {
  await page.goto('/');
  await expect(page).toHaveURL(/\/login$/);
  await checkPage(page, 'login');

  await page.getByLabel('Host password').fill('wrong-password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('alert')).toHaveText('That password is not right.');
  await checkPage(page, 'login error');

  await page.getByLabel('Host password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.locator('h1')).toContainText('Majlis');
  await checkPage(page, 'dashboard');
  const box = await page.getByRole('button', { name: 'Sign out' }).boundingBox();
  expect(box!.height).toBeGreaterThanOrEqual(44);

  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page).toHaveURL(/\/login$/);
  await page.goto('/households');
  await expect(page).toHaveURL(/\/login$/);
});
