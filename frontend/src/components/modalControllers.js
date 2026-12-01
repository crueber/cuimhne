import { renderExportModal, renderSyncModal } from './modals.js';

export function formatImportBanner(res, prefix = 'Imported') {
  const notes = [];
  if (res.linesSkipped) notes.push(`${res.linesSkipped} skipped lines`);
  if (res.filesFailed) notes.push(`${res.filesFailed} failed files`);
  const extra = notes.length > 0 ? `, ${notes.join(', ')}` : '';
  let warnTail = '';
  if (Array.isArray(res.warnings) && res.warnings.length > 0) {
    warnTail = ` — ${res.warnings[0]}`;
    if (res.warnings.length > 1) {
      warnTail += ` (+${res.warnings.length - 1} more)`;
    }
  }
  return {
    kind: res.filesFailed ? 'warning' : 'success',
    text: `${prefix} "${res.label}": ${res.messagesInserted} new messages (${res.messagesSkipped} duplicates skipped${extra})${warnTail}.`,
  };
}

export function createSyncModal({ state, ipc, onRenderModal, onReloadWorkspace, onRefreshAtlas, onUpdateBanner }) {
  return renderSyncModal({
    signalStatus: state.signalStatus,
    sources: state.sources,
    syncProgress: state.syncProgress,
    syncBusy: state.syncBusy,
    banner: state.modalBanner,
    confirmDeleteSourceId: state.confirmDeleteSourceId,
    importPassphraseMode: state.importPassphraseMode,
    pendingImportPath: state.pendingImportPath,
    updateSettings: state.updateSettings,
    updateInfo: state.updateInfo,
    updateBusy: state.updateBusy,
    onClose: () => {
      state.activeModal = null;
      onRenderModal();
    },
    onSyncNow: async () => {
      state.syncBusy = true;
      state.modalBanner = null;
      onRenderModal();
      try {
        const res = await ipc.SyncLocalSignal('', '');
        state.modalBanner = {
          kind: 'success',
          text: `Synced "${res.label}": ${res.messagesInserted} new messages, ${res.messagesSkipped} duplicates skipped, ${res.blobsStored} blobs stored.`,
        };
        state.sources = (await ipc.ListSources()) || [];
        await onReloadWorkspace();
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.syncBusy = false;
        onRenderModal();
      }
    },
    onPickImportFolder: async () => {
      try {
        const dir = await ipc.PickDirectory('Select Exported Signal / Cuimhne Folder');
        if (!dir) return;
        state.syncBusy = true;
        state.modalBanner = null;
        onRenderModal();
        const res = await ipc.ImportArchive(dir, '', '');
        state.modalBanner = formatImportBanner(res);
        state.sources = (await ipc.ListSources()) || [];
        await onReloadWorkspace();
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.syncBusy = false;
        onRenderModal();
      }
    },
    onPickImportFile: async () => {
      try {
        const file = await ipc.PickArchiveFile('Select Archive (.jsonl, .cuimhne, .sqlite, .json, .md, .html, .txt)');
        if (!file) return;
        if (file.toLowerCase().endsWith('.cuimhne')) {
          state.importPassphraseMode = true;
          state.pendingImportPath = file;
          state.modalBanner = null;
          onRenderModal();
          return;
        }
        state.syncBusy = true;
        state.modalBanner = null;
        onRenderModal();
        const res = await ipc.ImportArchive(file, '', '');
        state.modalBanner = formatImportBanner(res);
        state.sources = (await ipc.ListSources()) || [];
        await onReloadWorkspace();
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.syncBusy = false;
        onRenderModal();
      }
    },
    onConfirmImportWithPassphrase: async (path, pass) => {
      state.syncBusy = true;
      state.modalBanner = null;
      onRenderModal();
      try {
        const res = await ipc.ImportArchive(path, '', pass);
        state.importPassphraseMode = false;
        state.pendingImportPath = '';
        state.modalBanner = {
          kind: 'success',
          text: `Imported bundle "${res.label}": ${res.messagesInserted} new messages, ${res.blobsStored} encrypted blobs.`,
        };
        state.sources = (await ipc.ListSources()) || [];
        await onReloadWorkspace();
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.syncBusy = false;
        onRenderModal();
      }
    },
    onCancelImportPassphrase: () => {
      state.importPassphraseMode = false;
      state.pendingImportPath = '';
      onRenderModal();
    },
    onRequestDeleteSource: (id) => {
      state.confirmDeleteSourceId = id;
      onRenderModal();
    },
    onCancelDeleteSource: () => {
      state.confirmDeleteSourceId = '';
      onRenderModal();
    },
    onConfirmDeleteSource: async (id) => {
      state.syncBusy = true;
      state.modalBanner = null;
      onRenderModal();
      try {
        const pruned = await ipc.DeleteSource(id);
        state.confirmDeleteSourceId = '';
        state.modalBanner = {
          kind: 'success',
          text: `Source deleted and indexes updated (${pruned} unreferenced encrypted blobs pruned).`,
        };
        state.sources = (await ipc.ListSources()) || [];
        state.selectedConversationId = '';
        await onReloadWorkspace();
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.syncBusy = false;
        onRenderModal();
      }
    },
    onRebuildIndexes: async () => {
      state.syncBusy = true;
      onRenderModal();
      try {
        await ipc.RebuildIndexes();
        if (typeof ipc.ListSources === 'function') {
          state.sources = (await ipc.ListSources()) || [];
        }
        state.modalBanner = { kind: 'success', text: 'FTS5 search and daily activity heatmap indexes rebuilt.' };
        await onRefreshAtlas();
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.syncBusy = false;
        onRenderModal();
      }
    },
    onToggleAutoUpdate: async (enabled) => {
      state.updateBusy = true;
      onRenderModal();
      try {
        state.updateSettings = await ipc.SetAutoUpdateEnabled(Boolean(enabled));
        state.modalBanner = {
          kind: 'success',
          text: enabled
            ? 'Automatic daily GitHub update checks enabled.'
            : 'Automatic update checks disabled (offline-only mode).',
        };
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.updateBusy = false;
        onRenderModal();
      }
    },
    onCheckUpdates: async () => {
      state.updateBusy = true;
      state.modalBanner = null;
      onRenderModal();
      try {
        const res = await ipc.CheckForUpdates(true);
        state.updateInfo = res;
        state.updateDismissed = false;
        if (onUpdateBanner) onUpdateBanner();
        if (res.updateAvailable) {
          state.modalBanner = {
            kind: 'success',
            text: `Cuimhne ${res.latestVersion} is available. Click "Download & Install" to verify SHA-256 and update.`,
          };
        } else {
          state.modalBanner = {
            kind: 'success',
            text: res.latestVersion
              ? `Cuimhne is up to date (${res.currentVersion}; latest release ${res.latestVersion}).`
              : `Cuimhne is up to date (${res.currentVersion}).`,
          };
        }
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.updateBusy = false;
        onRenderModal();
      }
    },
    onInstallUpdate: async () => {
      state.updateBusy = true;
      state.modalBanner = { kind: 'success', text: 'Downloading release and verifying SHA-256 checksum…' };
      onRenderModal();
      try {
        await ipc.InstallUpdate();
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
        state.updateBusy = false;
        onRenderModal();
      }
    },
  });
}

export function createExportModal({ state, conv, ipc, onRenderModal, onRefreshEstimate }) {
  return renderExportModal({
    activeContactTitle: conv && conv.title,
    exportState: state.exportState,
    estimate: state.exportEstimate,
    busy: state.exportBusy,
    banner: state.modalBanner,
    onUpdateState: async (patch, recalc) => {
      state.exportState = { ...state.exportState, ...patch };
      if (recalc) {
        await onRefreshEstimate();
      }
      onRenderModal();
    },
    onBrowseDir: async () => {
      try {
        const dir = await ipc.PickDirectory('Select Export Destination');
        if (dir) {
          state.exportState = { ...state.exportState, destinationDir: dir };
          onRenderModal();
        }
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
        onRenderModal();
      }
    },
    onRunExport: async (bundlePassphrase) => {
      state.exportBusy = true;
      state.modalBanner = null;
      onRenderModal();
      try {
        const req = {
          scope: state.exportState.scope,
          conversationId: state.exportState.scope === 'contact' && conv ? conv.id : '',
          startDate: state.exportState.scope === 'date_range' ? state.exportState.startDate : '',
          endDate: state.exportState.scope === 'date_range' ? state.exportState.endDate : '',
          format: state.exportState.format,
          includeAttachments: state.exportState.includeAttachments,
          redactPII: Boolean(state.exportState.redactPII),
          destinationDir: state.exportState.destinationDir,
          bundlePassphrase: bundlePassphrase || '',
        };
        const res = await ipc.ExportArchive(req);
        state.modalBanner = {
          kind: 'success',
          text: `Exported ${res.messageCount} messages (${res.attachmentCount} attachments) to ${res.outputPath}`,
        };
      } catch (err) {
        state.modalBanner = { kind: 'error', text: String(err && err.message ? err.message : err) };
      } finally {
        state.exportBusy = false;
        onRenderModal();
      }
    },
    onClose: () => {
      state.activeModal = null;
      onRenderModal();
    },
  });
}
