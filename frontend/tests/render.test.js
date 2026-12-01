import test from 'node:test';
import assert from 'node:assert/strict';

function installMockDOM() {
  class FakeNode {}

  class FakeElement extends FakeNode {
    constructor(tag) {
      super();
      this.tagName = String(tag).toUpperCase();
      this.attributes = {};
      this.children = [];
      this.listeners = {};
      this.dataset = {};
      this.className = '';
      this.textContent = '';
      this.value = '';
      this.checked = false;
    }
    setAttribute(k, v) {
      this.attributes[k] = String(v);
    }
    getAttribute(k) {
      return this.attributes[k];
    }
    addEventListener(type, fn) {
      this.listeners[type] = fn;
    }
    appendChild(node) {
      this.children.push(node);
      return node;
    }
    replaceChildren(...nodes) {
      this.children = nodes;
    }
    flattenText() {
      if (this.nodeType === 3) return this.textContent;
      return this.children.map((c) => (typeof c.flattenText === 'function' ? c.flattenText() : c.textContent || '')).join('');
    }
  }

  class FakeText extends FakeNode {
    constructor(text) {
      super();
      this.nodeType = 3;
      this.textContent = String(text);
    }
  }

  globalThis.Node = FakeNode;
  globalThis.document = {
    createElement: (tag) => new FakeElement(tag),
    createElementNS: (_ns, tag) => new FakeElement(tag),
    createTextNode: (text) => new FakeText(text),
  };
}

test('atlasPanels renderTopbar and renderBottomHeader render safely without HTML injection', async () => {
  installMockDOM();
  const { renderTopbar, renderBottomHeader } = await import('../src/components/atlasPanels.js');

  const xssTitle = '<script>alert(1)</script> Sarah';
  const state = {
    sidebarCollapsed: false,
    allChatsMode: false,
    years: [2025, 2026],
    selectedYear: 2026,
    selectedDate: '2026-07-15',
    rangeStart: '',
    rangeEnd: '',
    activeTab: 'transcript',
    searchQuery: '',
    searchResponse: null,
    transcript: { messages: [], totalDayMessages: 0 },
  };

  const topbar = renderTopbar({
    state,
    conv: { id: 'c1', title: xssTitle },
    searchOn: false,
    onExpandSidebar: () => {},
    onSelectYear: () => {},
    onSearchInput: () => {},
    onClearSearch: () => {},
  });
  assert.equal(topbar.tagName, 'HEADER');
  assert.ok(topbar.flattenText().includes(xssTitle), 'untrusted title must appear strictly as literal text');

  // Verify no <script> element node was created in the DOM tree.
  const walkTags = (node, out = []) => {
    if (node.tagName) out.push(node.tagName);
    for (const ch of node.children || []) walkTags(ch, out);
    return out;
  };
  assert.ok(!walkTags(topbar).includes('SCRIPT'), 'must never construct a SCRIPT element');

  const headerNormal = renderBottomHeader({
    state,
    searchOn: false,
    onSelectTab: () => {},
    onClearRange: () => {},
  });
  assert.ok(headerNormal.flattenText().includes('Transcript'));
  assert.ok(headerNormal.flattenText().includes('Media & Files'));
  assert.ok(headerNormal.flattenText().includes('Links'));

  const headerSearch = renderBottomHeader({
    state: { ...state, searchResponse: { totalMatches: 42 } },
    searchOn: true,
    onSelectTab: () => {},
    onClearRange: () => {},
  });
  assert.ok(headerSearch.flattenText().includes('SEARCH RESULTS — 42 matches'));
});

test('renderSidebar displays formatted single-v app version and conversations', async () => {
  installMockDOM();
  const { renderSidebar } = await import('../src/components/sidebar.js');

  const sidebar = renderSidebar({
    conversations: [{ id: 'c1', title: 'Alice', messageCount: 12, isGroup: false }],
    selectedConversationId: 'c1',
    allChatsMode: false,
    contactFilter: '',
    collapsed: false,
    appVersion: 'v0.1.0',
    onToggleCollapse: () => {},
    onSelectAllChats: () => {},
    onSelectConversation: () => {},
    onContactFilterChange: () => {},
    onOpenSync: () => {},
    onOpenExport: () => {},
    onLock: () => {},
  });

  const text = sidebar.flattenText();
  assert.ok(text.includes('Alice'));
  assert.ok(text.includes('v0.1.0'));
  assert.ok(!text.includes('vv0.1.0'), 'sidebar must never render double v prefix');
});

test('renderVaultUnlock displays single-v version label and never vv0.1.0', async () => {
  installMockDOM();
  const { renderVaultUnlock } = await import('../src/components/vaultUnlock.js');

  const view = renderVaultUnlock({
    vaults: [{ vaultId: 'v1', name: 'Personal', dir: '/tmp/v1', keyMode: 'passphrase', messageCountHint: 42 }],
    selectedVaultDir: '/tmp/v1',
    appVersion: 'v0.1.0',
    error: '',
    busy: false,
    mode: 'unlock',
    onSelectVault: () => {},
    onUnlock: () => {},
    onCreate: () => {},
    onOpenFolder: () => {},
    onDeleteVault: () => {},
    onSetMode: () => {},
  });

  const text = view.flattenText();
  assert.ok(text.includes('v0.1.0'));
  assert.ok(!text.includes('vv0.1.0'), 'unlock screen must never render double v prefix');
});

test('renderExportModal shows plaintext warning, opt-in Redact PII, and clears bundle passphrase after submit', async () => {
  installMockDOM();
  const { renderExportModal } = await import('../src/components/modals.js');

  const findAll = (node, pred, out = []) => {
    if (pred(node)) out.push(node);
    for (const ch of node.children || []) findAll(ch, pred, out);
    return out;
  };

  // 1. Plaintext Markdown export: must show warning banner and opt-in Redact PII checkbox (default off).
  let patched = null;
  const plainModal = renderExportModal({
    activeContactTitle: 'Alice',
    exportState: {
      scope: 'contact',
      format: 'markdown',
      includeAttachments: true,
      redactPII: false,
      destinationDir: '/tmp/out',
      startDate: '',
      endDate: '',
    },
    estimate: { messageCount: 5, attachmentCount: 1, estimatedBytes: 1024 },
    busy: false,
    banner: null,
    onUpdateState: (patch) => {
      patched = patch;
    },
    onBrowseDir: () => {},
    onRunExport: () => {},
    onClose: () => {},
  });
  const plainText = plainModal.flattenText();
  assert.ok(plainText.includes('Plaintext export'), 'plaintext format must display warning banner');
  assert.ok(plainText.includes('Redact PII'), 'plaintext format must expose Redact PII toggle');
  const checkboxes = findAll(plainModal, (n) => n.tagName === 'INPUT' && n.getAttribute('type') === 'checkbox');
  const redactBox = checkboxes.find((n) => n.checked === false);
  assert.ok(redactBox, 'Redact PII checkbox must default to unchecked');
  redactBox.checked = true;
  redactBox.listeners.change({ target: redactBox });
  assert.deepEqual(patched, { redactPII: true });

  // 2. Encrypted .cuimhne bundle: passes passphrase to onRunExport and clears DOM input immediately.
  let submittedPass = null;
  const bundleModal = renderExportModal({
    activeContactTitle: 'Alice',
    exportState: {
      scope: 'contact',
      format: 'cuimhne',
      includeAttachments: true,
      redactPII: false,
      destinationDir: '/tmp/out',
      startDate: '',
      endDate: '',
    },
    estimate: { messageCount: 5, attachmentCount: 1, estimatedBytes: 1024 },
    busy: false,
    banner: null,
    onUpdateState: () => {},
    onBrowseDir: () => {},
    onRunExport: (pass) => {
      submittedPass = pass;
    },
    onClose: () => {},
  });
  const passInput = findAll(bundleModal, (n) => n.tagName === 'INPUT' && n.getAttribute('type') === 'password')[0];
  assert.ok(passInput, 'cuimhne bundle format must render a passphrase input');
  passInput.value = 'bundle-secret-pass';
  const exportBtn = findAll(bundleModal, (n) => n.tagName === 'BUTTON' && n.flattenText().includes('Export Archive'))[0];
  assert.ok(exportBtn, 'Export Archive button must be rendered');
  await exportBtn.listeners.click({});
  assert.equal(submittedPass, 'bundle-secret-pass');
  assert.equal(passInput.value, '', 'passphrase DOM input must be cleared immediately after submission');
});

test('renderVaultUnlock hides Delete Archive and shows guidance for external vault folders', async () => {
  installMockDOM();
  const { renderVaultUnlock } = await import('../src/components/vaultUnlock.js');

  const view = renderVaultUnlock({
    vaults: [
      {
        vaultId: '/external/backup',
        name: '/external/backup',
        dir: '/external/backup',
        keyMode: 'passphrase',
        messageCountHint: 0,
        isExternal: true,
      },
    ],
    selectedVaultDir: '/external/backup',
    appVersion: 'v0.1.0',
    error: '',
    busy: false,
    mode: 'unlock',
    onSelectVault: () => {},
    onUnlock: () => {},
    onCreate: () => {},
    onOpenFolder: () => {},
    onDeleteVault: () => {},
    onSetMode: () => {},
  });

  const text = view.flattenText();
  assert.ok(!text.includes('Delete Archive'), 'external vault must not offer in-app Delete Archive');
  assert.ok(text.includes('OS file manager'), 'external vault must direct user to OS file manager for removal');
});

test('modalControllers createExportModal wires ExportArchive IPC, redactPII, and banner updates', async () => {
  installMockDOM();
  const { createExportModal } = await import('../src/components/modalControllers.js');

  const findAll = (node, pred, out = []) => {
    if (pred(node)) out.push(node);
    for (const ch of node.children || []) findAll(ch, pred, out);
    return out;
  };

  let exportedReq = null;
  let renderCalls = 0;
  let estimateCalls = 0;
  const state = {
    activeModal: 'export',
    exportBusy: false,
    modalBanner: null,
    exportEstimate: { messageCount: 12, attachmentCount: 2, estimatedBytes: 4096 },
    exportState: {
      scope: 'contact',
      format: 'cuimhne',
      includeAttachments: true,
      redactPII: true,
      destinationDir: '/tmp/exports',
      startDate: '',
      endDate: '',
    },
  };
  const fakeIPC = {
    PickDirectory: async () => '/tmp/picked',
    ExportArchive: async (req) => {
      exportedReq = req;
      return { messageCount: 12, attachmentCount: 2, outputPath: '/tmp/exports/out.cuimhne' };
    },
  };

  const modal = createExportModal({
    state,
    conv: { id: 'conv-123', title: 'Alice' },
    ipc: fakeIPC,
    onRenderModal: () => {
      renderCalls++;
    },
    onRefreshEstimate: async () => {
      estimateCalls++;
    },
  });

  const passInput = findAll(modal, (n) => n.tagName === 'INPUT' && n.getAttribute('type') === 'password')[0];
  assert.ok(passInput, 'expected passphrase input in bundle export controller modal');
  passInput.value = 'controller-pass-99';

  const exportBtn = findAll(modal, (n) => n.tagName === 'BUTTON' && n.flattenText().includes('Export Archive'))[0];
  await exportBtn.listeners.click({});

  assert.equal(exportedReq.conversationId, 'conv-123');
  assert.equal(exportedReq.redactPII, true);
  assert.equal(exportedReq.bundlePassphrase, 'controller-pass-99');
  assert.equal(passInput.value, '', 'controller must keep passphrase DOM clearing intact');
  assert.equal(state.exportBusy, false);
  assert.equal(state.modalBanner.kind, 'success');
  assert.ok(state.modalBanner.text.includes('/tmp/exports/out.cuimhne'));
  assert.ok(renderCalls >= 2, 'controller must re-render modal on busy start and completion');

  // Scope change triggers estimate refresh.
  const allScopeBtn = findAll(modal, (n) => n.tagName === 'BUTTON' && n.flattenText() === 'All Chats')[0];
  assert.ok(allScopeBtn, 'expected All Chats scope button');
  await allScopeBtn.listeners.click({});
  assert.equal(state.exportState.scope, 'all');
  assert.equal(estimateCalls, 1);
});

test('formatImportBanner and renderSyncModal render partial-failure warnings with warn-banner class', async () => {
  installMockDOM();
  const { formatImportBanner } = await import('../src/components/modalControllers.js');
  const { renderSyncModal } = await import('../src/components/modals.js');

  const banner = formatImportBanner({
    label: 'ArchiveDir',
    messagesInserted: 4,
    messagesSkipped: 1,
    linesSkipped: 3,
    filesFailed: 2,
    warnings: ['backup.jsonl: unsupported version', 'huge.html: exceeds 64 MiB'],
  });
  assert.equal(banner.kind, 'warning');
  assert.ok(banner.text.includes('3 skipped lines'));
  assert.ok(banner.text.includes('2 failed files'));
  assert.ok(banner.text.includes('backup.jsonl: unsupported version (+1 more)'));

  const modal = renderSyncModal({
    signalStatus: { detected: false, detectedPath: '' },
    sources: [],
    syncProgress: null,
    syncBusy: false,
    banner,
    confirmDeleteSourceId: '',
    importPassphraseMode: false,
    pendingImportPath: '',
    onClose: () => {},
    onSyncNow: () => {},
    onPickImportFolder: () => {},
    onPickImportFile: () => {},
    onConfirmImportWithPassphrase: () => {},
    onCancelImportPassphrase: () => {},
    onRequestDeleteSource: () => {},
    onCancelDeleteSource: () => {},
    onConfirmDeleteSource: () => {},
    onRebuildIndexes: () => {},
  });

  const findAll = (node, pred, out = []) => {
    if (pred(node)) out.push(node);
    for (const ch of node.children || []) findAll(ch, pred, out);
    return out;
  };
  const warnNodes = findAll(modal, (n) => n.className === 'warn-banner');
  const successNodes = findAll(modal, (n) => n.className === 'success-banner');
  assert.equal(warnNodes.length, 1, 'partial failure banner must render with warn-banner class');
  assert.equal(successNodes.length, 0, 'partial failure banner must NOT render with success-banner class');
  assert.ok(warnNodes[0].flattenText().includes('2 failed files'));
});

test('renderSyncModal exposes Automatic Updates opt-out toggle and Download & Install control', async () => {
  installMockDOM();
  const { renderSyncModal } = await import('../src/components/modals.js');

  let toggledVal = null;
  let installClicked = false;
  const modal = renderSyncModal({
    signalStatus: { detected: false, detectedPath: '' },
    sources: [],
    syncProgress: null,
    syncBusy: false,
    banner: null,
    confirmDeleteSourceId: '',
    importPassphraseMode: false,
    pendingImportPath: '',
    updateSettings: { autoUpdateEnabled: true, currentVersion: 'v0.1.3', lastUpdateCheckAt: 0 },
    updateInfo: { currentVersion: 'v0.1.3', latestVersion: 'v0.2.0', updateAvailable: true },
    updateBusy: false,
    onClose: () => {},
    onSyncNow: () => {},
    onPickImportFolder: () => {},
    onPickImportFile: () => {},
    onConfirmImportWithPassphrase: () => {},
    onCancelImportPassphrase: () => {},
    onRequestDeleteSource: () => {},
    onCancelDeleteSource: () => {},
    onConfirmDeleteSource: () => {},
    onRebuildIndexes: () => {},
    onToggleAutoUpdate: (v) => {
      toggledVal = v;
    },
    onCheckUpdates: () => {},
    onInstallUpdate: () => {
      installClicked = true;
    },
  });

  const findAll = (node, pred, out = []) => {
    if (pred(node)) out.push(node);
    for (const ch of node.children || []) findAll(ch, pred, out);
    return out;
  };
  const cb = findAll(modal, (n) => n.tagName === 'INPUT' && n.getAttribute('type') === 'checkbox')[0];
  assert.ok(cb, 'expected Automatic Updates opt-out checkbox');
  cb.checked = false;
  cb.listeners.change({ target: cb });
  assert.equal(toggledVal, false, 'unchecking Automatic Updates must invoke onToggleAutoUpdate(false)');

  const installBtn = findAll(modal, (n) => n.tagName === 'BUTTON' && n.flattenText().includes('Download & Install v0.2.0'))[0];
  assert.ok(installBtn, 'expected Download & Install button when updateAvailable is true');
  installBtn.listeners.click({});
  assert.equal(installClicked, true);
});

test('formatRelativeSync uses singular and plural units properly', async () => {
  const { formatRelativeSync } = await import('../src/components/modals.js');
  const now = 1_750_000_000_000;
  assert.equal(formatRelativeSync(0, now), 'Never');
  assert.equal(formatRelativeSync(now - 30_000, now), 'Just now');
  assert.equal(formatRelativeSync(now - 60_000, now), '1 min ago');
  assert.equal(formatRelativeSync(now - 5 * 60_000, now), '5 mins ago');
  assert.equal(formatRelativeSync(now - 3_600_000, now), '1 hour ago');
  assert.equal(formatRelativeSync(now - 8 * 3_600_000, now), '8 hours ago');
});

test('createSyncModal refreshes sources list after RebuildIndexes succeeds', async () => {
  installMockDOM();
  const { createSyncModal } = await import('../src/components/modalControllers.js');

  const findAll = (node, pred, out = []) => {
    if (pred(node)) out.push(node);
    for (const ch of node.children || []) findAll(ch, pred, out);
    return out;
  };

  let rebuilt = false;
  let refreshedAtlas = false;
  const state = {
    signalStatus: { detected: false, detectedPath: '' },
    sources: [
      { id: 's1', label: 'Signal Desktop', sourceType: 'signal_desktop', osPlatform: 'macos', messageCount: 10, lastSyncedAt: 1000 },
      { id: 's2', label: 'Signal Desktop', sourceType: 'signal_desktop', osPlatform: 'macos', messageCount: 10, lastSyncedAt: 2000 },
    ],
    syncProgress: null,
    syncBusy: false,
    modalBanner: null,
    confirmDeleteSourceId: '',
    importPassphraseMode: false,
    pendingImportPath: '',
    updateSettings: { autoUpdateEnabled: true, currentVersion: 'v0.1.7', lastUpdateCheckAt: 0 },
    updateInfo: null,
    updateBusy: false,
  };
  const modal = createSyncModal({
    state,
    ipc: {
      RebuildIndexes: async () => {
        rebuilt = true;
      },
      ListSources: async () => [
        { id: 's2', label: 'Signal Desktop', sourceType: 'signal_desktop', osPlatform: 'macos', messageCount: 10, lastSyncedAt: 2000 },
      ],
    },
    onRenderModal: () => {},
    onReloadWorkspace: async () => {},
    onRefreshAtlas: async () => {
      refreshedAtlas = true;
    },
    onUpdateBanner: () => {},
  });

  const rebuildBtn = findAll(modal, (n) => n.tagName === 'BUTTON' && n.flattenText().includes('Rebuild FTS5'))[0];
  assert.ok(rebuildBtn, 'expected Rebuild FTS5 button');
  await rebuildBtn.listeners.click({});

  assert.equal(rebuilt, true);
  assert.equal(refreshedAtlas, true);
  assert.equal(state.sources.length, 1, 'RebuildIndexes must refresh state.sources in place');
  assert.equal(state.sources[0].id, 's2');
});
