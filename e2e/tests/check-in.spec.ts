import { test, expect, checkPage, signIn } from './fixtures';

// The same door flow with JS (htmx swaps parts of the page) and without it
// (plain forms, POST-redirect-GET). Both must behave the same for the host.
for (const js of [true, false]) {
  test.describe(js ? 'with JavaScript (htmx)' : 'without JavaScript', () => {
    test.use({ javaScriptEnabled: js });
    // axe and the layout checks run scripts in the page, which a page with
    // JS turned off refuses; the markup is the same, so the JS run checks it.
    const check = js ? checkPage : async () => {};

    test('door check-in: search, check in, refuse over the limit, undo, no match, show everyone', async ({ page }) => {
      await signIn(page);
      await page.getByRole('link', { name: 'Door' }).click();
      await expect(page).toHaveURL(/\/checkin$/);
      const total = page.getByTestId('door-total');
      await expect(total).toHaveText(/^0 of \d+ expected people have arrived · 0 of 8 coming households$/);
      await expect(page.getByTestId('door-row')).toHaveCount(12);
      await check(page, 'door');

      await page.getByLabel('Name or invite code').fill('pak long');
      await page.getByRole('button', { name: 'Search', exact: true }).click();
      await expect(page.getByTestId('door-row')).toHaveCount(1);
      const name = 'Keluarga Pak Long Ismail';
      const box = page.getByLabel('People arrived for ' + name);
      await expect(box).toHaveValue('6');
      await box.fill('5');
      await page.getByRole('button', { name: 'Check in ' + name }).click();
      await expect(page.getByTestId('notice')).toHaveText('Checked in ' + name + ': 5 people.');
      expect(new URL(page.url()).searchParams.get('q')).toBe('pak long');
      // Without JS the browser followed the redirect; htmx stayed on the page.
      expect(new URL(page.url()).searchParams.has('done')).toBe(!js);
      await expect(total).toHaveText(/^5 of \d+ expected people have arrived · 1 of 8 coming households$/);
      await expect(page.getByTestId('arrived')).toHaveText('Arrived: 5 people');
      await check(page, 'after check-in');

      await page.getByLabel('People arrived for ' + name).fill('99');
      await page.getByRole('button', { name: 'Update ' + name }).click();
      await expect(page.getByTestId('error')).toContainText('Type a number from 0 to 6 for ' + name);
      await expect(page.getByLabel('People arrived for ' + name)).toHaveAttribute('aria-invalid', 'true');
      await expect(total).toHaveText(/^5 of /);
      await check(page, 'check-in error');

      await page.getByRole('button', { name: 'Undo check-in for ' + name }).click();
      await expect(page.getByTestId('notice')).toHaveText('Undid the check-in for ' + name + '.');
      await expect(total).toHaveText(/^0 of /);

      await page.getByLabel('Name or invite code').fill('zzz nobody');
      await page.getByRole('button', { name: 'Search', exact: true }).click();
      await expect(page.locator('ul.door li')).toContainText('No household matches');
      await page.getByRole('link', { name: 'Show everyone' }).click();
      await expect(page.getByTestId('door-row')).toHaveCount(12);
    });
  });
}
