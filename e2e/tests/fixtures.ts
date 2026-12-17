import { test as base, expect, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { spawn, execFileSync, type ChildProcess } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';

// Test-only password, not a secret: CI sets its own made-up value in the env.
export const PASSWORD = process.env.KENDURI_HOST_PASSWORD || 'local-e2e-made-up-password';
const BIN = process.env.KENDURI_BIN || path.join(__dirname, '..', '.bin', 'kenduri');

// Some steps answer 4xx on purpose (wrong password 422, stale import 409).
// Chromium logs those as console errors; everything else fails the test.
// A test that opens a 404 page on purpose adds 404 with
// test.use({ allowedStatuses: [404, 409, 422] }).
const statusLog = (codes: number[]) => new RegExp(`Failed to load resource: the server responded with a status of (${codes.join('|')})`);

type Server = {
  url: string;
  // linkFor returns the guest link of a seeded household (uses the -links flag).
  linkFor(household: string): string;
};

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const s = net.createServer();
    s.once('error', reject);
    s.listen(0, '127.0.0.1', () => {
      const port = (s.address() as net.AddressInfo).port;
      s.close(() => resolve(port));
    });
  });
}

async function waitHealthy(url: string, proc: ChildProcess, log: () => string) {
  for (let i = 0; i < 100; i++) {
    if (proc.exitCode !== null) throw new Error('kenduri exited early:\n' + log());
    try {
      const r = await fetch(url + '/healthz');
      if (r.ok) return;
    } catch {
      // not listening yet
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error('kenduri did not become healthy:\n' + log());
}

export const test = base.extend<{ server: Server; consoleErrors: string[]; allowedStatuses: number[]; serverArgs: string[] }>({
  allowedStatuses: [[409, 422], { option: true }],
  // Extra kenduri flags for one test file, e.g. a short -live-every so the
  // dashboard polls quickly: test.use({ serverArgs: ['-live-every', '1s'] }).
  serverArgs: [[], { option: true }],
  server: async ({ serverArgs }, use) => {
    const dir = mkdtempSync(path.join(os.tmpdir(), 'kenduri-e2e-'));
    const db = path.join(dir, 'kenduri.db');
    const port = await freePort();
    const url = `http://127.0.0.1:${port}`;
    let output = '';
    const proc = spawn(BIN, ['-db', db, '-seed', '-addr', `127.0.0.1:${port}`, ...serverArgs], {
      env: { ...process.env, KENDURI_HOST_PASSWORD: PASSWORD },
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    proc.stdout!.on('data', (d) => (output += d));
    proc.stderr!.on('data', (d) => (output += d));
    try {
      await waitHealthy(url, proc, () => output);
      await use({
        url,
        linkFor(household) {
          const out = execFileSync(BIN, ['-db', db, '-links', url], { encoding: 'utf8' });
          const line = out.split('\n').find((l) => l.split('\t')[0] === household);
          if (!line) throw new Error(`no seeded household named ${household}`);
          return line.split('\t')[1];
        },
      });
    } finally {
      proc.kill();
      await new Promise((r) => (proc.exitCode !== null ? r(null) : proc.once('exit', r)));
      rmSync(dir, { recursive: true, force: true });
    }
  },
  baseURL: async ({ server }, use) => {
    await use(server.url);
  },
  // Collects console errors and page errors; checked after every test.
  consoleErrors: [
    async ({ page, allowedStatuses }, use) => {
      const expected = statusLog(allowedStatuses);
      const errors: string[] = [];
      page.on('console', (m) => {
        if (m.type() === 'error' && !expected.test(m.text())) errors.push(m.text());
      });
      page.on('pageerror', (e) => errors.push(String(e)));
      await use(errors);
      expect(errors, 'console errors').toEqual([]);
    },
    { auto: true },
  ],
});

export { expect };

// checkPage asserts: no axe violations, no horizontal scrolling, and touch
// targets in <main> and the language switcher at least 44 px tall.
export async function checkPage(page: Page, label: string) {
  const axe = await new AxeBuilder({ page }).analyze();
  expect(
    axe.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`),
    `${label}: axe violations`,
  ).toEqual([]);
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  expect(overflow, `${label}: horizontal overflow`).toBe(false);
  const small = await page.evaluate(() =>
    [
      ...document.querySelectorAll(
        'main a, main button, main input:not([type=hidden]):not([type=checkbox]):not([type=radio]), main select, main label.check, nav.langs a',
      ),
    ]
      .map((e) => [(e.textContent || '').trim().slice(0, 30) || (e as HTMLInputElement).name, Math.round(e.getBoundingClientRect().height)] as const)
      .filter(([, h]) => h < 44),
  );
  expect(small, `${label}: touch targets under 44 px`).toEqual([]);
}

export async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Host password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/$/);
}
