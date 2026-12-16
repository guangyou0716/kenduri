import { execFileSync } from 'node:child_process';
import path from 'node:path';

// Builds the server once for the whole run. KENDURI_BIN skips the build and
// uses an existing binary (for example one CI already built).
export default function globalSetup() {
  if (process.env.KENDURI_BIN) return;
  const out = path.join(__dirname, '.bin', 'kenduri');
  execFileSync('go', ['build', '-o', out, './cmd/kenduri'], {
    cwd: path.join(__dirname, '..'),
    env: { ...process.env, CGO_ENABLED: '0' },
    stdio: 'inherit',
  });
}
