import './styles/tokens.css';
import './styles/app.css';

import { initIPC } from './api/ipc.js';
import { el } from './lib/dom.js';
import { applyConversationSwitch, resolveTargetDate, resolveTargetYear } from './lib/atlasNav.js';
import { parseFilterTokens, toggleQueryToken } from './lib/query.js';
import { renderVaultUnlock } from './components/vaultUnlock.js';
import { renderSidebar } from './components/sidebar.js';
import { renderHeatmap } from './components/heatmap.js';
import { renderSearchFilterChips } from './components/searchResults.js';
import { renderBottomBody, renderBottomHeader, renderTopbar } from './components/atlasPanels.js';
import { createExportModal, createSyncModal } from './components/modalControllers.js';

let ipc = null;
const root = document.getElementById('app');
const modalRoot = document.getElementById('modal-root') || root;

const previewCache = new Map();
let atlasSlots = null;

const state = {
  // Vault & lock
  vaultStatus: { unlocked: false, appVersion: 'dev' },
  vaults: [],
  selectedVaultDir: '',
  unlockMode: 'unlock', // 'unlock' | 'create' | 'confirm-delete'
  unlockError: '',
  unlockBusy: false,
  workspaceError: '',
  workspaceLoading: false,

  // Navigation & layout
  sidebarCollapsed: false,
  allChatsMode: false,
  contactFilter: '',
  conversations: [],
  selectedConversationId: '',
  years: [new Date().getFullYear()],
  selectedYear: new Date().getFullYear(),
  selectedDate: '',
  rangeStart: '',
  rangeEnd: '',
  activeTab: 'transcript', // 'transcript' | 'media' | 'links'
  activeHour: -1,

  // Atlas Data
  heatmap: { days: {}, dayChars: {}, totalMessages: 0, totalChars: 0, maxDayCount: 0, maxDayChars: 0 },
  transcript: { messages: [], hourlyCounts: new Array(24).fill(0) },
  loadingMoreTranscript: false,
  mediaItems: [],
  linkItems: [],

  // Search
  searchQuery: '',
  searchResponse: null,

  // Modals
  activeModal: null, // null | 'sync' | 'export'
  signalStatus: null,
  sources: [],
  syncProgress: null,
  syncBusy: false,
  modalBanner: null,
  confirmDeleteSourceId: '',
  importPassphraseMode: false,
  pendingImportPath: '',

  exportState: {
    scope: 'contact',
    format: 'cuimhne',
    includeAttachments: true,
    redactPII: false,
    destinationDir: '',
    startDate: '',
    endDate: '',
  },
  exportEstimate: null,
  exportBusy: false,

  // Auto-updates (daily GitHub Releases check, opt-out)
  updateSettings: { autoUpdateEnabled: true, currentVersion: 'dev', lastUpdateCheckAt: 0 },
  updateInfo: null,
  updateBusy: false,
  updateDismissed: false,
};

let searchTimer = null;
let atlasLoadGen = 0;
let searchGen = 0;

function activeConversation() {
  return state.conversations.find((c) => c.id === state.selectedConversationId) || null;
}

function isSearchActive() {
  return state.searchQuery.trim().length > 0;
}

async function loadBlobPreview(sha256, mimeType, onReady) {
  if (!sha256) return;
  if (previewCache.has(sha256)) {
    onReady(previewCache.get(sha256));
    return;
  }
  try {
    const dataUrl = await ipc.GetBlobPreviewDataURL(sha256, mimeType);
    if (dataUrl) {
      previewCache.set(sha256, dataUrl);
      onReady(dataUrl);
    }
  } catch {
    // Non-previewable or missing blob safely ignored.
  }
}

function renderFatalIPCError(err) {
  atlasSlots = null;
  modalRoot.replaceChildren();
  root.replaceChildren(
    el(
      'div',
      { className: 'fatal-ipc-card', role: 'alert' },
      el('h2', {}, 'Cuimhne Desktop Bridge Unavailable'),
      el('p', { style: 'color:var(--text-secondary);font-size:13.5px;' }, String(err && err.message ? err.message : err)),
      el('p', { style: 'color:var(--text-muted);font-size:12px;' }, 'Cuimhne refuses to fall back to mock data in production builds. Launch the native desktop application instead.')
    )
  );
}

async function bootstrap() {
  try {
    ipc = await initIPC();
  } catch (err) {
    renderFatalIPCError(err);
    return;
  }

  ipc.onEvent('cuimhne:sync-progress', (p) => {
    state.syncProgress = p;
    renderModal();
  });
  ipc.onEvent('cuimhne:update-available', (info) => {
    state.updateInfo = info;
    state.updateDismissed = false;
    if (state.vaultStatus.unlocked) {
      updateAtlasSlots({ update: true });
    }
    if (state.activeModal === 'sync') {
      renderModal();
    }
  });

  try {
    state.vaultStatus = await ipc.GetVaultStatus();
    state.vaults = (await ipc.ListVaults()) || [];
    if (typeof ipc.GetUpdateSettings === 'function') {
      state.updateSettings = await ipc.GetUpdateSettings();
    }
  } catch (err) {
    state.unlockError = String(err && err.message ? err.message : err);
  }
  if (state.vaults.length > 0 && !state.selectedVaultDir) {
    state.selectedVaultDir = state.vaults[0].dir;
  }

  if (state.vaultStatus.unlocked) {
    await loadUnlockedWorkspace();
  } else {
    render();
  }
}

async function loadUnlockedWorkspace() {
  state.workspaceError = '';
  try {
    state.conversations = (await ipc.ListConversations(state.contactFilter)) || [];
    if (!state.allChatsMode && !state.selectedConversationId && state.conversations.length > 0) {
      state.selectedConversationId = state.conversations[0].id;
    }
    await refreshAtlasData({ sidebar: true, jumpToLatest: true });
  } catch (err) {
    state.workspaceError = String(err && err.message ? err.message : err);
    updateAtlasSlots({ error: true });
  }
}

async function refreshAtlasData({ sidebar = false, jumpToLatest = false } = {}) {
  const gen = ++atlasLoadGen;
  state.workspaceLoading = true;
  state.workspaceError = '';
  const scopeConvId = state.allChatsMode ? '' : state.selectedConversationId;
  try {
    const years = (await ipc.GetYears(scopeConvId)) || [];
    if (gen !== atlasLoadGen) return;
    state.years = years.length > 0 ? years : [new Date().getFullYear()];
    state.selectedYear = resolveTargetYear(state.years, state.selectedYear, { jumpToLatest });

    const heatmap = await ipc.GetHeatmap(scopeConvId, state.selectedYear);
    if (gen !== atlasLoadGen) return;
    state.heatmap = heatmap;

    const needsDate = jumpToLatest || !state.selectedDate || !state.selectedDate.startsWith(`${state.selectedYear}-`);
    if (needsDate) {
      const latest = await ipc.GetLatestActiveDate(scopeConvId);
      if (gen !== atlasLoadGen) return;
      state.selectedDate = resolveTargetDate({
        selectedYear: state.selectedYear,
        currentDate: state.selectedDate,
        latestActiveDate: latest,
        heatmapDays: state.heatmap.days,
        jumpToLatest,
      });
    }

    if (isSearchActive()) {
      await runSearch();
      if (sidebar) updateAtlasSlots({ sidebar: true, topbar: true });
      return;
    }

    await refreshBottomTab();
    if (gen !== atlasLoadGen) return;
  } catch (err) {
    if (gen !== atlasLoadGen) return;
    state.workspaceError = String(err && err.message ? err.message : err);
  } finally {
    if (gen === atlasLoadGen) {
      state.workspaceLoading = false;
      updateAtlasSlots({ sidebar, topbar: true, error: true, chips: true, heatmap: true, bottom: true });
    }
  }
}

async function refreshBottomTab() {
  const scopeConvId = state.allChatsMode ? '' : state.selectedConversationId;
  const hasRange = Boolean(state.rangeStart && state.rangeEnd && state.rangeStart !== state.rangeEnd);
  if (state.activeTab === 'transcript') {
    if (hasRange) {
      state.transcript = await ipc.GetRangeTranscript(scopeConvId, state.rangeStart, state.rangeEnd, 500, 0);
    } else if (scopeConvId && state.selectedDate) {
      state.transcript = await ipc.GetDayTranscript(scopeConvId, state.selectedDate, 500, 0);
    } else if (!scopeConvId && state.selectedDate) {
      state.transcript = await ipc.GetRangeTranscript('', state.selectedDate, state.selectedDate, 500, 0);
    } else {
      state.transcript = { messages: [], hourlyCounts: new Array(24).fill(0) };
    }
  } else if (state.activeTab === 'media') {
    state.mediaItems =
      (await ipc.ListMedia({
        conversationId: scopeConvId,
        startDate: state.rangeStart,
        endDate: state.rangeEnd,
        limit: 200,
        offset: 0,
      })) || [];
  } else if (state.activeTab === 'links') {
    state.linkItems =
      (await ipc.ListLinks({
        conversationId: scopeConvId,
        startDate: state.rangeStart,
        endDate: state.rangeEnd,
        limit: 200,
        offset: 0,
      })) || [];
  }
}

function syncTopbarTitleAndYear() {
  if (!atlasSlots) return;
  const conv = activeConversation();
  const searchOn = isSearchActive();
  const titleEl = atlasSlots.topbarHost.querySelector('.topbar-title');
  if (titleEl) {
    titleEl.textContent =
      searchOn && state.allChatsMode
        ? `Search Results: "${state.searchQuery.trim()}"`
        : state.allChatsMode
          ? 'All Chats'
          : (conv && conv.title) || 'Cuimhne Activity Atlas';
  }
  const yearBtns = atlasSlots.topbarHost.querySelectorAll('.year-tab');
  for (const btn of yearBtns) {
    const isSel = Number(btn.textContent) === state.selectedYear;
    btn.className = `year-tab${isSel ? ' active' : ''}`;
    btn.setAttribute('aria-selected', isSel ? 'true' : 'false');
  }
}

async function runSearch() {
  const gen = ++searchGen;
  const q = state.searchQuery.trim();
  if (!q) {
    state.searchResponse = null;
    await refreshBottomTab();
    if (gen === searchGen) {
      syncTopbarTitleAndYear();
      updateAtlasSlots({ chips: true, heatmap: true, bottom: true, error: true });
    }
    return;
  }
  const scopeConvId = state.allChatsMode ? '' : state.selectedConversationId;
  try {
    const res = await ipc.Search({
      query: q,
      conversationId: scopeConvId,
      limit: 100,
      offset: 0,
    });
    if (gen !== searchGen) return;
    state.searchResponse = res;
    if (state.searchResponse && state.searchResponse.hitMap) {
      const hitDates = Object.keys(state.searchResponse.hitMap).sort();
      const curPrefix = `${state.selectedYear}-`;
      if (hitDates.length > 0 && !hitDates.some((d) => d.startsWith(curPrefix))) {
        const latestHitYear = Number(hitDates[hitDates.length - 1].slice(0, 4));
        if (latestHitYear > 0) state.selectedYear = latestHitYear;
      }
    }
  } catch (err) {
    if (gen !== searchGen) return;
    state.workspaceError = String(err && err.message ? err.message : err);
  }
  syncTopbarTitleAndYear();
  updateAtlasSlots({ chips: true, heatmap: true, bottom: true, error: true });
}

async function jumpToContext(messageId, conversationId) {
  state.allChatsMode = false;
  state.selectedConversationId = conversationId;
  state.searchQuery = '';
  state.searchResponse = null;
  state.activeTab = 'transcript';
  state.rangeStart = '';
  state.rangeEnd = '';

  const tr = await ipc.GetMessageContext(messageId);
  state.transcript = tr;
  state.selectedDate = tr.localDate;
  if (tr.localDate && tr.localDate.length >= 4) {
    state.selectedYear = Number(tr.localDate.slice(0, 4));
  }
  const years = (await ipc.GetYears(conversationId)) || [];
  if (years.length > 0) state.years = years;
  state.heatmap = await ipc.GetHeatmap(conversationId, state.selectedYear);
  updateAtlasSlots({ sidebar: true, topbar: true, chips: true, heatmap: true, bottom: true });
}

async function openSyncModal() {
  state.activeModal = 'sync';
  state.modalBanner = null;
  state.syncProgress = null;
  state.confirmDeleteSourceId = '';
  state.importPassphraseMode = false;
  state.pendingImportPath = '';
  state.signalStatus = await ipc.DetectLocalSignal();
  state.sources = (await ipc.ListSources()) || [];
  if (typeof ipc.GetUpdateSettings === 'function') {
    state.updateSettings = await ipc.GetUpdateSettings();
  }
  renderModal();
}

async function openExportModal() {
  const conv = activeConversation();
  state.activeModal = 'export';
  state.modalBanner = null;
  state.exportState = {
    ...state.exportState,
    scope: !state.allChatsMode && conv ? 'contact' : 'all',
  };
  await refreshExportEstimate();
  renderModal();
}

async function refreshExportEstimate() {
  const conv = activeConversation();
  const req = {
    scope: state.exportState.scope,
    conversationId: state.exportState.scope === 'contact' && conv ? conv.id : '',
    startDate: state.exportState.scope === 'date_range' ? state.exportState.startDate : '',
    endDate: state.exportState.scope === 'date_range' ? state.exportState.endDate : '',
  };
  try {
    state.exportEstimate = await ipc.EstimateExport(req);
  } catch {
    state.exportEstimate = null;
  }
}

function buildSidebarPanel() {
  return renderSidebar({
    conversations: state.conversations,
    selectedConversationId: state.selectedConversationId,
    allChatsMode: state.allChatsMode,
    contactFilter: state.contactFilter,
    collapsed: state.sidebarCollapsed,
    appVersion: state.vaultStatus.appVersion,
    onToggleCollapse: () => {
      state.sidebarCollapsed = !state.sidebarCollapsed;
      updateAtlasSlots({ sidebar: true, topbar: true });
    },
    onSelectAllChats: async () => {
      applyConversationSwitch(state, { allChatsMode: true });
      await refreshAtlasData({ sidebar: true, jumpToLatest: true });
    },
    onSelectConversation: async (id) => {
      applyConversationSwitch(state, { allChatsMode: false, conversationId: id });
      await refreshAtlasData({ sidebar: true, jumpToLatest: true });
    },
    onContactFilterChange: async (val) => {
      state.contactFilter = val;
      state.conversations = (await ipc.ListConversations(val)) || [];
      updateAtlasSlots({ sidebar: true });
      const elInput = root.querySelector('.sidebar input[type="search"]');
      if (elInput) {
        elInput.focus();
        elInput.setSelectionRange(val.length, val.length);
      }
    },
    onOpenSync: openSyncModal,
    onOpenExport: openExportModal,
    onLock: async () => {
      await ipc.LockVault();
      previewCache.clear();
      state.vaultStatus = await ipc.GetVaultStatus();
      state.vaults = (await ipc.ListVaults()) || [];
      state.activeModal = null;
      state.unlockError = '';
      state.unlockMode = 'unlock';
      render();
    },
  });
}

function buildTopbarPanel(conv, searchOn) {
  return renderTopbar({
    state,
    conv,
    searchOn,
    onExpandSidebar: () => {
      state.sidebarCollapsed = false;
      updateAtlasSlots({ sidebar: true, topbar: true });
    },
    onSelectYear: async (yr) => {
      state.selectedYear = yr;
      state.selectedDate = '';
      state.rangeStart = '';
      state.rangeEnd = '';
      state.activeHour = -1;
      await refreshAtlasData();
    },
    onSearchInput: (val) => {
      state.searchQuery = val;
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => {
        runSearch();
      }, 160);
    },
    onClearSearch: async () => {
      state.searchQuery = '';
      state.searchResponse = null;
      await refreshBottomTab();
      updateAtlasSlots({ topbar: true, chips: true, heatmap: true, bottom: true });
    },
  });
}

function buildChipsPanel(conv, searchOn) {
  if (!searchOn && !state.allChatsMode) return null;
  const yearSpanLabel =
    state.years.length > 1 ? `${state.years[0]}–${state.years[state.years.length - 1]}` : String(state.years[0] || '');
  return renderSearchFilterChips({
    activeContactTitle: conv && conv.title,
    allChatsMode: state.allChatsMode,
    parsedTokens: parseFilterTokens(state.searchQuery),
    yearSpanLabel,
    onClearContactScope: async () => {
      applyConversationSwitch(state, { allChatsMode: true });
      await refreshAtlasData({ sidebar: true, jumpToLatest: true });
    },
    onSetAllChats: async () => {
      applyConversationSwitch(state, { allChatsMode: !state.allChatsMode });
      await refreshAtlasData({ sidebar: true, jumpToLatest: true });
    },
    onToggleToken: async (tok) => {
      state.searchQuery = toggleQueryToken(state.searchQuery, tok);
      await runSearch();
      updateAtlasSlots({ topbar: true });
    },
  });
}

function buildHeatmapPanel(searchOn) {
  return renderHeatmap({
    year: state.selectedYear,
    dayCounts: searchOn && state.searchResponse ? state.searchResponse.hitMap : state.heatmap.days,
    dayChars: searchOn ? null : state.heatmap.dayChars,
    selectedDate: state.selectedDate,
    rangeStart: state.rangeStart,
    rangeEnd: state.rangeEnd,
    hitMode: searchOn,
    searchSummary:
      searchOn && state.searchResponse
        ? {
            total: state.searchResponse.totalMatches,
            days: state.searchResponse.matchDays,
            contacts: state.searchResponse.matchContacts,
          }
        : null,
    onSelectDate: async (isoDate) => {
      state.selectedDate = isoDate;
      state.activeHour = -1;
      state.rangeStart = '';
      state.rangeEnd = '';
      if (state.activeTab === 'media' || state.activeTab === 'links') {
        state.rangeStart = isoDate;
        state.rangeEnd = isoDate;
      }
      const clearedSearch = Boolean(searchOn && !state.allChatsMode && state.selectedConversationId);
      if (clearedSearch) {
        state.searchQuery = '';
        state.searchResponse = null;
        state.activeTab = 'transcript';
      }
      await refreshBottomTab();
      updateAtlasSlots({ topbar: clearedSearch, chips: clearedSearch, heatmap: true, bottom: true });
    },
    onSelectRange: async (startISO, endISO) => {
      state.selectedDate = startISO;
      state.rangeStart = startISO;
      state.rangeEnd = endISO;
      state.activeHour = -1;
      const clearedSearch = Boolean(searchOn);
      if (clearedSearch) {
        state.searchQuery = '';
        state.searchResponse = null;
        state.activeTab = 'transcript';
      }
      await refreshBottomTab();
      updateAtlasSlots({ topbar: clearedSearch, chips: clearedSearch, heatmap: true, bottom: true });
    },
  });
}

function buildBottomPanels(searchOn) {
  const clearRange = async () => {
    state.rangeStart = '';
    state.rangeEnd = '';
    await refreshBottomTab();
    updateAtlasSlots({ heatmap: true, bottom: true });
  };
  const header = renderBottomHeader({
    state,
    searchOn,
    onSelectTab: async (tabId) => {
      state.activeTab = tabId;
      await refreshBottomTab();
      updateAtlasSlots({ bottom: true });
    },
    onClearRange: clearRange,
  });
  const body = renderBottomBody({
    state,
    searchOn,
    previewCache,
    onLoadPreview: loadBlobPreview,
    onSelectHour: (hr) => {
      state.activeHour = hr;
      updateAtlasSlots({ bottom: true });
    },
    onLoadMore: async () => {
      if (state.loadingMoreTranscript) return;
      const scopeConvId = state.allChatsMode ? '' : state.selectedConversationId;
      const start = state.rangeStart || state.selectedDate;
      const end = state.rangeEnd || state.selectedDate;
      const offset = (state.transcript.messages || []).length;
      state.loadingMoreTranscript = true;
      updateAtlasSlots({ bottom: true });
      try {
        const nextPage = await ipc.GetRangeTranscript(scopeConvId, start, end, 500, offset);
        state.transcript = {
          ...state.transcript,
          messages: [...(state.transcript.messages || []), ...(nextPage.messages || [])],
        };
      } finally {
        state.loadingMoreTranscript = false;
        updateAtlasSlots({ bottom: true });
      }
    },
    onJumpToContext: jumpToContext,
    onClearRange: clearRange,
  });
  return { header, body };
}

function buildUpdateBanner() {
  if (!state.updateInfo || !state.updateInfo.updateAvailable || state.updateDismissed) {
    return null;
  }
  return el(
    'div',
    { className: 'update-banner', role: 'status' },
    el(
      'span',
      {},
      `Cuimhne ${state.updateInfo.latestVersion} is available (current: ${state.updateInfo.currentVersion}). SHA-256 verified from GitHub Releases.`
    ),
    el(
      'div',
      { className: 'update-banner-actions' },
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-primary',
          style: 'padding:4px 10px;font-size:12px;',
          disabled: state.updateBusy,
          onClick: async () => {
            state.updateBusy = true;
            updateAtlasSlots({ update: true });
            try {
              await ipc.InstallUpdate();
            } catch (err) {
              state.workspaceError = String(err && err.message ? err.message : err);
              state.updateBusy = false;
              updateAtlasSlots({ update: true, error: true });
            }
          },
        },
        state.updateBusy ? 'Installing…' : 'Download & Install'
      ),
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-secondary',
          style: 'padding:4px 8px;font-size:12px;',
          disabled: state.updateBusy,
          onClick: () => {
            state.updateDismissed = true;
            updateAtlasSlots({ update: true });
          },
        },
        'Later'
      )
    )
  );
}

function mountAtlasShell() {
  const sidebarHost = el('div', { style: 'display:contents;' });
  const topbarHost = el('div', { style: 'display:contents;' });
  const updateHost = el('div', { style: 'display:contents;' });
  const errorHost = el('div', { style: 'display:contents;' });
  const chipsHost = el('div', { style: 'display:contents;' });
  const heatmapHost = el('div', { style: 'display:contents;' });
  const bottomPanel = el('section', { className: 'bottom-panel' });
  const mainCol = el('main', { className: 'atlas-main' }, topbarHost, updateHost, errorHost, chipsHost, heatmapHost, bottomPanel);
  const shell = el('div', { className: 'atlas-shell' }, sidebarHost, mainCol);
  atlasSlots = { shell, sidebarHost, topbarHost, updateHost, errorHost, chipsHost, heatmapHost, bottomPanel };
  root.replaceChildren(shell);
}

function updateAtlasSlots(dirty = {}) {
  if (!state.vaultStatus.unlocked) {
    render();
    return;
  }
  if (!atlasSlots) {
    mountAtlasShell();
    dirty = { sidebar: true, topbar: true, update: true, error: true, chips: true, heatmap: true, bottom: true };
  }
  const conv = activeConversation();
  const searchOn = isSearchActive();

  if (dirty.sidebar) {
    atlasSlots.sidebarHost.replaceChildren(buildSidebarPanel());
  }
  if (dirty.topbar) {
    atlasSlots.topbarHost.replaceChildren(buildTopbarPanel(conv, searchOn));
  }
  if (dirty.update) {
    const upd = buildUpdateBanner();
    atlasSlots.updateHost.replaceChildren(...(upd ? [upd] : []));
  }
  if (dirty.error) {
    const banner = state.workspaceError
      ? el('div', { className: 'error-banner', role: 'alert', style: 'margin:8px 16px 0;' }, state.workspaceError)
      : null;
    atlasSlots.errorHost.replaceChildren(...(banner ? [banner] : []));
  }
  if (dirty.chips) {
    const chips = buildChipsPanel(conv, searchOn);
    atlasSlots.chipsHost.replaceChildren(...(chips ? [chips] : []));
  }
  if (dirty.heatmap) {
    atlasSlots.heatmapHost.replaceChildren(buildHeatmapPanel(searchOn));
  }
  if (dirty.bottom) {
    const { header, body } = buildBottomPanels(searchOn);
    atlasSlots.bottomPanel.replaceChildren(header, body);
  }
}

function renderActiveModal() {
  if (state.activeModal === 'sync') {
    return createSyncModal({
      state,
      ipc,
      onRenderModal: renderModal,
      onReloadWorkspace: loadUnlockedWorkspace,
      onRefreshAtlas: refreshAtlasData,
      onUpdateBanner: () => updateAtlasSlots({ update: true }),
    });
  }
  if (state.activeModal === 'export') {
    return createExportModal({
      state,
      conv: activeConversation(),
      ipc,
      onRenderModal: renderModal,
      onRefreshEstimate: refreshExportEstimate,
    });
  }
  return null;
}

function renderModal() {
  if (!state.vaultStatus.unlocked || !state.activeModal) {
    modalRoot.replaceChildren();
    return;
  }
  const modalNode = renderActiveModal();
  if (modalNode) {
    modalRoot.replaceChildren(modalNode);
  } else {
    modalRoot.replaceChildren();
  }
}

function render() {
  if (!state.vaultStatus.unlocked) {
    atlasSlots = null;
    state.activeModal = null;
    modalRoot.replaceChildren();
    root.replaceChildren(
      renderVaultUnlock({
        vaults: state.vaults,
        selectedVaultDir: state.selectedVaultDir,
        appVersion: state.vaultStatus.appVersion,
        error: state.unlockError,
        busy: state.unlockBusy,
        mode: state.unlockMode,
        onSelectVault: (dir) => {
          state.selectedVaultDir = dir;
          state.unlockError = '';
          render();
        },
        onSetMode: (m) => {
          state.unlockMode = m;
          state.unlockError = '';
          render();
        },
        onUnlock: async (dir, pass) => {
          state.unlockBusy = true;
          state.unlockError = '';
          render();
          try {
            state.vaultStatus = await ipc.UnlockVault(dir, pass);
            await loadUnlockedWorkspace();
          } catch (err) {
            state.unlockError = String(err && err.message ? err.message : err);
            render();
          } finally {
            state.unlockBusy = false;
          }
        },
        onCreate: async (name, pass) => {
          state.unlockBusy = true;
          state.unlockError = '';
          render();
          try {
            state.vaultStatus = await ipc.CreateVault(name, '', pass);
            state.vaults = (await ipc.ListVaults()) || [];
            state.selectedVaultDir = state.vaultStatus.vaultDir;
            state.unlockMode = 'unlock';
            await loadUnlockedWorkspace();
          } catch (err) {
            state.unlockError = String(err && err.message ? err.message : err);
            render();
          } finally {
            state.unlockBusy = false;
          }
        },
        onOpenFolder: async () => {
          try {
            const dir = await ipc.PickDirectory('Open Cuimhne Archive Folder');
            if (!dir) return;
            if (!state.vaults.some((v) => v.dir === dir)) {
              state.vaults = [
                ...state.vaults,
                { vaultId: dir, name: dir, dir, keyMode: 'passphrase', messageCountHint: 0, isExternal: true },
              ];
            }
            state.selectedVaultDir = dir;
            state.unlockMode = 'unlock';
            state.unlockError = '';
            render();
          } catch (err) {
            state.unlockError = String(err && err.message ? err.message : err);
            render();
          }
        },
        onDeleteVault: async (dir) => {
          state.unlockBusy = true;
          state.unlockError = '';
          render();
          try {
            await ipc.DeleteVault(dir);
            state.vaults = (await ipc.ListVaults()) || [];
            state.selectedVaultDir = state.vaults.length > 0 ? state.vaults[0].dir : '';
            state.unlockMode = state.vaults.length > 0 ? 'unlock' : 'create';
          } catch (err) {
            state.unlockError = String(err && err.message ? err.message : err);
          } finally {
            state.unlockBusy = false;
            render();
          }
        },
      })
    );
    return;
  }

  if (!atlasSlots) {
    updateAtlasSlots({ sidebar: true, topbar: true, error: true, chips: true, heatmap: true, bottom: true });
  }
  renderModal();
}

// Global keyboard shortcuts (Escape closes modals, / focuses search, Ctrl/Cmd+B collapses sidebar).
window.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') {
    if (state.activeModal) {
      state.activeModal = null;
      renderModal();
      return;
    }
    if (state.searchQuery) {
      state.searchQuery = '';
      state.searchResponse = null;
      refreshBottomTab().then(() => updateAtlasSlots({ topbar: true, chips: true, heatmap: true, bottom: true }));
    }
    return;
  }
  if (!state.vaultStatus.unlocked) return;

  const tag = (e.target && e.target.tagName) || '';
  if (e.key === '/' && tag !== 'INPUT' && tag !== 'TEXTAREA' && !state.activeModal) {
    e.preventDefault();
    const inp = document.getElementById('global-search-input');
    if (inp) inp.focus();
  } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'b' && !state.activeModal) {
    e.preventDefault();
    state.sidebarCollapsed = !state.sidebarCollapsed;
    updateAtlasSlots({ sidebar: true, topbar: true });
  }
});

window.addEventListener('unhandledrejection', (event) => {
  const reason = event && event.reason;
  const msg = String(reason && reason.message ? reason.message : reason || 'Unexpected error');
  if (state.vaultStatus && state.vaultStatus.unlocked) {
    state.workspaceError = msg;
    updateAtlasSlots({ error: true });
  } else {
    state.unlockError = msg;
    render();
  }
});

bootstrap();
