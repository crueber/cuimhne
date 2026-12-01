import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const frontendDir = path.resolve(__dirname, '..');

test('production frontend/dist excludes mockFixture and includes strict CSP', () => {
  const indexHtml = fs.readFileSync(path.join(frontendDir, 'dist', 'index.html'), 'utf8');
  assert.match(indexHtml, /Content-Security-Policy/, 'dist/index.html must include a CSP meta tag');
  assert.match(indexHtml, /connect-src 'none'/, 'CSP must block network connections');

  const assetsDir = path.join(frontendDir, 'dist', 'assets');
  const jsFiles = fs.readdirSync(assetsDir).filter((f) => f.endsWith('.js'));
  assert.ok(jsFiles.length > 0, 'expected built JS bundle in dist/assets');
  for (const f of jsFiles) {
    const code = fs.readFileSync(path.join(assetsDir, f), 'utf8');
    assert.ok(!code.includes('createMockIPC'), `production bundle ${f} must not include createMockIPC`);
    assert.ok(!code.includes('/Users/demo'), `production bundle ${f} must not include mockFixture paths`);
    assert.ok(!code.includes('innerHTML'), `production bundle ${f} must not use innerHTML`);
  }
});

test('initIPC fails closed when Wails desktop bridge is absent', async () => {
  const { initIPC, IPCUnavailableError } = await import('../src/api/ipc.js');
  await assert.rejects(() => initIPC(), IPCUnavailableError);
});

test('formatVersionLabel never produces double v prefix', async () => {
  const { formatVersionLabel } = await import('../src/components/sidebar.js');
  assert.equal(formatVersionLabel('v0.1.0'), 'v0.1.0');
  assert.equal(formatVersionLabel('V1.2.3'), 'v1.2.3');
  assert.equal(formatVersionLabel('0.1.0'), 'v0.1.0');
  assert.equal(formatVersionLabel('dev'), 'dev');
  assert.equal(formatVersionLabel(''), 'v0.1.0');
});
