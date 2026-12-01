import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';

function loadSiteDownloadModule() {
  const scriptPath = path.resolve(import.meta.dirname, '../../site/download.js');
  const code = fs.readFileSync(scriptPath, 'utf8');
  const sandbox = { globalThis: {} };
  sandbox.globalThis = sandbox;
  vm.runInNewContext(code, sandbox, { filename: scriptPath });
  return sandbox.CuimhneSiteDownload;
}

function makeFakeElement(attrs = {}, text = '') {
  const map = new Map(Object.entries(attrs));
  return {
    textContent: text,
    getAttribute: (k) => (map.has(k) ? map.get(k) : null),
    setAttribute: (k, v) => map.set(k, String(v)),
  };
}

test('site download.js detects desktop OSes and falls back to releases on mobile', () => {
  const dl = loadSiteDownloadModule();
  assert.equal(dl.detectPlatform({ platform: 'MacIntel', userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)' }).key, 'macos');
  assert.equal(dl.detectPlatform({ userAgentData: { platform: 'macOS' }, userAgent: '' }).key, 'macos');
  assert.equal(dl.detectPlatform({ platform: 'Win32', userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)' }).key, 'windows');
  assert.equal(dl.detectPlatform({ platform: 'Linux x86_64', userAgent: 'Mozilla/5.0 (X11; Linux x86_64)' }).key, 'linux');
  assert.equal(dl.detectPlatform({ platform: 'iPhone', userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)' }), null);
  assert.equal(dl.detectPlatform({ platform: 'Linux armv8l', userAgent: 'Mozilla/5.0 (Linux; Android 15)' }), null);
});

test('site download.js wires direct OS download CTA and preserves GitHub Releases hyperlink', () => {
  const dl = loadSiteDownloadModule();
  const heroCta = makeFakeElement({ href: 'https://github.com/crueber/cuimhne/releases/latest' }, 'Download Now');
  const navBtn = makeFakeElement({ href: 'https://github.com/crueber/cuimhne/releases/latest' }, 'Download');
  const releasesLink = makeFakeElement({ href: 'https://github.com/crueber/cuimhne/releases/latest' }, 'GitHub Releases');
  const winCard = makeFakeElement({ 'data-platform-download': 'windows', href: 'https://github.com/crueber/cuimhne/releases/latest' });
  const macCard = makeFakeElement({ 'data-platform-download': 'macos', href: 'https://github.com/crueber/cuimhne/releases/latest' });
  const linCard = makeFakeElement({ 'data-platform-download': 'linux', href: 'https://github.com/crueber/cuimhne/releases/latest' });

  const fakeDoc = {
    querySelectorAll(sel) {
      if (sel === '[data-download-cta]') return [heroCta];
      if (sel === '[data-download-nav]') return [navBtn];
      if (sel === '[data-releases-link]') return [releasesLink];
      if (sel === '[data-platform-download]') return [winCard, macCard, linCard];
      return [];
    },
  };

  dl.applyDownloadLinks(fakeDoc, { platform: 'MacIntel', userAgent: 'Macintosh' }, 'v0.1.7', null);

  assert.equal(heroCta.textContent, 'Download for macOS');
  assert.equal(heroCta.getAttribute('href'), 'https://github.com/crueber/cuimhne/releases/download/v0.1.7/cuimhne-v0.1.7-macos-arm64.zip');
  assert.equal(navBtn.getAttribute('href'), 'https://github.com/crueber/cuimhne/releases/download/v0.1.7/cuimhne-v0.1.7-macos-arm64.zip');
  assert.equal(releasesLink.getAttribute('href'), 'https://github.com/crueber/cuimhne/releases/latest');
  assert.ok(releasesLink.textContent.includes('v0.1.7'));
  assert.equal(winCard.getAttribute('href'), 'https://github.com/crueber/cuimhne/releases/download/v0.1.7/cuimhne-v0.1.7-windows-amd64.zip');
  assert.equal(linCard.getAttribute('href'), 'https://github.com/crueber/cuimhne/releases/download/v0.1.7/cuimhne-v0.1.7-linux-amd64.tar.gz');
});

test('site download.js rejects untrusted release asset download URLs', () => {
  const dl = loadSiteDownloadModule();
  const parsed = dl.extractAssetMapFromRelease({
    tag_name: 'v0.1.8',
    assets: [
      { name: 'cuimhne-v0.1.8-macos-arm64.zip', browser_download_url: 'https://evil.example/cuimhne-v0.1.8-macos-arm64.zip' },
      { name: 'cuimhne-v0.1.8-windows-amd64.zip', browser_download_url: 'https://github.com/crueber/cuimhne/releases/download/v0.1.8/cuimhne-v0.1.8-windows-amd64.zip' },
    ],
  });
  assert.equal(parsed.tag, 'v0.1.8');
  assert.equal(parsed.urls.macos, undefined, 'must reject non-GitHub-release URLs');
  assert.equal(parsed.urls.windows, 'https://github.com/crueber/cuimhne/releases/download/v0.1.8/cuimhne-v0.1.8-windows-amd64.zip');
});
