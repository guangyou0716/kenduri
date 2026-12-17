import path from 'node:path';
import { test, expect, checkPage, PASSWORD } from './fixtures';

// The host pages in Bahasa Melayu and Simplified Chinese: sign-in, dashboard,
// guest list (add / edit / remove), CSV import and the door page, with their
// error messages. Every page is checked with axe, overflow and touch targets.

const DATA = path.join(__dirname, '..', 'data');
const PAK_LONG = 'Keluarga Pak Long Ismail';

test.describe('Bahasa Melayu', () => {
  test('host signs in, manages guests, imports a file and checks people in, all in BM', async ({ page }) => {
    await page.goto('/login?lang=ms');
    await expect(page.locator('html')).toHaveAttribute('lang', 'ms');
    await expect(page.locator('h1')).toHaveText('Log masuk tuan rumah');
    await checkPage(page, 'BM login');
    await page.getByLabel('Kata laluan tuan rumah').fill('wrong-password');
    await page.getByRole('button', { name: 'Log masuk' }).click();
    await expect(page.getByRole('alert')).toHaveText('Kata laluan itu salah.');
    await checkPage(page, 'BM login error');
    await page.getByLabel('Kata laluan tuan rumah').fill(PASSWORD);
    await page.getByRole('button', { name: 'Log masuk' }).click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.locator('html')).toHaveAttribute('lang', 'ms');
    await expect(page.getByRole('heading', { name: 'Jumlah kehadiran' })).toBeVisible();
    await expect(page.getByTestId('replied')).toHaveText('9 daripada 12 jemputan');
    await checkPage(page, 'BM dashboard');

    const host = page.getByRole('navigation', { name: 'Tuan rumah' });
    await host.getByRole('link', { name: 'Tetamu' }).click();
    await expect(page.locator('h1')).toHaveText('Senarai tetamu');
    const wa = await page.getByRole('link', { name: /Kongsi di WhatsApp/ }).first().getAttribute('href');
    expect(decodeURIComponent(wa!.split('text=')[1])).toMatch(/^Assalamualaikum & salam sejahtera .+! Anda dijemput ke /);
    await page.getByRole('button', { name: 'Tambah jemputan' }).click();
    await expect(page.getByTestId('error')).toHaveText('Sila taip nama untuk jemputan ini (maksimum 80 aksara).');
    await checkPage(page, 'BM add error');
    await page.getByLabel('Nama tetamu atau keluarga').fill('Keluarga Ujian BM');
    await page.getByLabel('Pihak', { exact: true }).selectOption({ label: 'Pihak lelaki' });
    await page.getByLabel('Maksimum berapa orang').fill('3');
    await page.getByRole('button', { name: 'Tambah jemputan' }).click();
    await expect(page.getByTestId('notice')).toHaveText('Keluarga Ujian BM telah ditambah. Hantar pautan mereka di bawah.');
    await checkPage(page, 'BM after add');

    await page.getByRole('link', { name: 'Sunting Keluarga Ujian BM' }).click();
    await expect(page.locator('h1')).toHaveText('Sunting jemputan');
    await page.getByRole('button', { name: 'Buang jemputan' }).click();
    await expect(page.getByTestId('remove-error')).toHaveText('Tandakan kotak untuk mengesahkan, kemudian tekan Buang jemputan.');
    await checkPage(page, 'BM remove needs tick');
    await page.getByLabel('Ya, buang Keluarga Ujian BM').check();
    await page.getByRole('button', { name: 'Buang jemputan' }).click();
    await expect(page.getByTestId('notice')).toHaveText('Jemputan telah dibuang.');

    await page.getByTestId('import').click();
    await expect(page.locator('h1')).toHaveText('Import jemputan');
    await checkPage(page, 'BM import upload');
    await page.getByLabel('Fail CSV').setInputFiles(path.join(DATA, 'import-good.csv'));
    await page.getByRole('button', { name: 'Pratonton import' }).click();
    await expect(page.getByTestId('summary')).toHaveText('3 jemputan sedia untuk diimport · 3 baris akan dilangkau.');
    await checkPage(page, 'BM import preview');
    await page.getByRole('button', { name: 'Import 3 jemputan' }).click();
    await expect(page.getByTestId('notice')).toHaveText('3 jemputan telah diimport. Hantar pautan kepada setiap keluarga di bawah.');

    await host.getByRole('link', { name: 'Pintu masuk' }).click();
    await expect(page.locator('h1')).toHaveText('Daftar masuk di pintu');
    await expect(page.getByTestId('door-total')).toHaveText(/^0 daripada \d+ orang yang dijangka telah tiba · 0 daripada 8 keluarga/);
    await checkPage(page, 'BM door');
    await page.getByLabel('Nama atau kod jemputan').fill('pak long');
    await page.getByRole('button', { name: 'Cari', exact: true }).click();
    // With JS the search swaps the list in place: wait for it before typing.
    await expect(page.getByTestId('door-row')).toHaveCount(1);
    await page.getByLabel('Bilangan yang tiba untuk ' + PAK_LONG).fill('5');
    await page.getByRole('button', { name: 'Daftar masuk ' + PAK_LONG }).click();
    await expect(page.getByTestId('notice')).toHaveText(PAK_LONG + ' telah daftar masuk: 5 orang.');
    await expect(page.getByTestId('arrived')).toHaveText('Sudah tiba: 5 orang');
    await checkPage(page, 'BM after check-in');
  });
});

test.describe('Simplified Chinese', () => {
  test('host switches to 中文 and sees errors in Chinese on the guest list, door and import pages', async ({ page }) => {
    await page.goto('/login');
    await page.getByLabel('Host password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page).toHaveURL(/\/$/);
    await page.getByRole('navigation', { name: 'Language' }).getByRole('link', { name: '中文' }).click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'zh-Hans');
    await expect(page.getByRole('link', { name: '中文' })).toHaveAttribute('aria-current', 'true');
    await expect(page.getByRole('heading', { name: '人数统计' })).toBeVisible();
    await expect(page.getByTestId('replied')).toHaveText('12 份邀请中已回复 9 份');
    await checkPage(page, 'ZH dashboard');

    const host = page.getByRole('navigation', { name: '主人家' });
    await host.getByRole('link', { name: '宾客' }).click();
    await expect(page.locator('h1')).toHaveText('宾客名单');
    await page.getByLabel('宾客或家庭名称').fill('测试');
    await page.getByLabel('最多几人').fill('99');
    await page.getByRole('button', { name: '新增邀请' }).click();
    await expect(page.getByTestId('error')).toHaveText('人数必须是 1 到 30 之间的整数。');
    await checkPage(page, 'ZH add error');

    await page.getByRole('link', { name: '编辑 Tan family (office)', exact: true }).click();
    await expect(page.locator('h1')).toHaveText('编辑邀请');
    await checkPage(page, 'ZH edit');

    await host.getByRole('link', { name: '入口签到' }).click();
    await expect(page.locator('h1')).toHaveText('入口签到');
    await page.getByLabel('名称或邀请码').fill('pak long');
    await page.getByRole('button', { name: '搜索', exact: true }).click();
    await expect(page.getByTestId('matches')).toContainText('“pak long”：共 12 户，显示 1 户。');
    // The language links keep the search.
    expect(await page.getByRole('link', { name: 'English' }).getAttribute('href')).toBe('/checkin?lang=en&q=pak+long');
    await page.getByLabel('到达人数 （' + PAK_LONG + '）').fill('99');
    await page.getByRole('button', { name: '签到 ' + PAK_LONG }).click();
    await expect(page.getByTestId('error')).toHaveText('请为 ' + PAK_LONG + ' 输入 0 到 6 之间的数字（其邀请最多 6 人）。');
    await checkPage(page, 'ZH check-in error');

    await page.goto('/households/import');
    await page.getByLabel('CSV 文件').setInputFiles(path.join(DATA, 'import-bad.csv'));
    await page.getByRole('button', { name: '预览导入' }).click();
    await expect(page.getByTestId('error')).toHaveText('第一行必须是列名 household、side 和 invited_pax。');
    await checkPage(page, 'ZH import error');

    await host.getByRole('button', { name: '退出登录' }).click();
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.locator('h1')).toHaveText('主人家登录');
  });
});
