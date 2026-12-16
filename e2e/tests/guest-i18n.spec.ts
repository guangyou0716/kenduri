import { test, expect, checkPage } from './fixtures';

// The guest page in Bahasa Melayu and Simplified Chinese. Seeded Sesi 1 has
// 2 places left, so 3 people are refused and 2 fit.

test.describe('Bahasa Melayu', () => {
  test('switcher link sets BM; errors, saved notice and the cookie stay in BM', async ({ page, server }) => {
    const link = server.linkFor('Keluarga Cikgu Salmah');
    await page.goto(link);
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await page.getByRole('navigation', { name: 'Language' }).getByRole('link', { name: 'Bahasa Melayu' }).click();
    await expect(page).toHaveURL(/\?lang=ms$/);
    await expect(page.locator('html')).toHaveAttribute('lang', 'ms');
    await expect(page.getByRole('link', { name: 'Bahasa Melayu' })).toHaveAttribute('aria-current', 'true');
    await expect(page.getByText('Jemputan untuk')).toBeVisible();
    await expect(page.getByTestId('left').first()).toHaveText('Tinggal 2 tempat');
    await checkPage(page, 'BM guest form');

    await page.getByLabel(/Sesi 1/).check();
    await page.getByLabel('Berapa orang (termasuk anda)?').selectOption('3');
    await page.getByLabel('Nota untuk tuan rumah (pilihan)').fill('Satu kerusi roda');
    await page.getByRole('button', { name: 'Hantar jawapan' }).click();
    await expect(page.getByRole('alert')).toContainText('tempat dalam sesi itu tidak mencukupi');
    await expect(page.locator('#note')).toHaveValue('Satu kerusi roda');
    await checkPage(page, 'BM guest error');

    await page.locator('#pax').selectOption('2');
    await page.getByRole('button', { name: 'Hantar jawapan' }).click();
    await expect(page).toHaveURL(/\?saved=1&lang=ms$/);
    await expect(page.getByRole('status')).toContainText('Terima kasih! Jawapan anda telah disimpan.');
    await expect(page.getByTestId('current')).toContainText('hadir, 2 orang, Sesi 1 (11:00–13:00).');
    await expect(page.getByRole('button', { name: 'Kemas kini jawapan' })).toBeVisible();
    await checkPage(page, 'BM guest saved');

    // The plain link remembers BM through the cookie.
    await page.goto(link);
    await expect(page.locator('html')).toHaveAttribute('lang', 'ms');
    await expect(page.getByRole('navigation', { name: 'Bahasa' })).toBeVisible();
  });
});

test.describe('Simplified Chinese', () => {
  test.use({ locale: 'zh-CN' });

  test('browser language gives ZH; decline is saved in ZH; switching back to English works', async ({ page, server }) => {
    await page.goto(server.linkFor('Surau committee'));
    await expect(page.locator('html')).toHaveAttribute('lang', 'zh-Hans');
    await expect(page.getByRole('group', { name: '您会出席吗？' })).toBeVisible();
    await expect(page.getByTestId('when')).toContainText('年');
    await checkPage(page, 'ZH guest form');

    // No session chosen -> translated error.
    await page.getByRole('button', { name: '提交回复' }).click();
    await expect(page.getByRole('alert')).toHaveText('请选择一个时段。');
    await checkPage(page, 'ZH guest error');

    await page.getByLabel('抱歉，我们无法出席').check();
    await page.getByRole('button', { name: '提交回复' }).click();
    await expect(page).toHaveURL(/\?saved=1&lang=zh$/);
    await expect(page.getByRole('status')).toContainText('谢谢！您的回复已保存。');
    await expect(page.getByTestId('current')).toHaveText(/您目前的回复：\s*不出席。/);
    await checkPage(page, 'ZH guest saved');

    await page.getByRole('navigation', { name: '语言' }).getByRole('link', { name: 'English' }).click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await expect(page.getByTestId('current')).toContainText('not coming');
  });

  test.describe('not found', () => {
    // The 404 is the point of this test, so its console log is expected.
    test.use({ allowedStatuses: [404] });

    test('unknown invite code shows a ZH not-found page', async ({ page }) => {
      const res = await page.goto('/i/NOSUCHCODE');
      expect(res?.status()).toBe(404);
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('找不到邀请');
      await expect(page.locator('html')).toHaveAttribute('lang', 'zh-Hans');
      await checkPage(page, 'ZH not found');
    });
  });
});
