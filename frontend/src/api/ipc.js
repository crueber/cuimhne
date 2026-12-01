/**
 * Strict fail-closed Wails IPC client wrapper.
 * Zero HTTP calls, zero network sockets. Calls window.go.app.App directly in Wails.
 * Mock IPC is only loaded in explicit dev mode (import.meta.env.DEV && VITE_ENABLE_MOCK === '1')
 * so mockFixture.js is tree-shaken out of production bundles and never fails open.
 */
let cachedClient = null;

export class IPCUnavailableError extends Error {
  constructor(message) {
    super(message);
    this.name = 'IPCUnavailableError';
  }
}

export async function initIPC() {
  if (cachedClient) return cachedClient;

  const wailsApp =
    typeof window !== 'undefined' &&
    window.go &&
    window.go.app &&
    (window.go.app.IPCFacade || window.go.app.App);
  if (wailsApp) {
    cachedClient = {
      isMock: false,
      onEvent(name, fn) {
        if (window.runtime && typeof window.runtime.EventsOn === 'function') {
          return window.runtime.EventsOn(name, fn);
        }
        return () => {};
      },
      GetVaultStatus: () => wailsApp.GetVaultStatus(),
      ListVaults: () => wailsApp.ListVaults(),
      CreateVault: (name, dir, pass) => wailsApp.CreateVault(name, dir, pass),
      UnlockVault: (dir, pass) => wailsApp.UnlockVault(dir, pass),
      LockVault: () => wailsApp.LockVault(),
      DeleteVault: (dir) => wailsApp.DeleteVault(dir),
      ListConversations: (filter) => wailsApp.ListConversations(filter),
      GetYears: (convId) => wailsApp.GetYears(convId),
      GetHeatmap: (convId, year) => wailsApp.GetHeatmap(convId, year),
      GetLatestActiveDate: (convId) => wailsApp.GetLatestActiveDate(convId),
      GetDayTranscript: (convId, localDate, limit, offset) => wailsApp.GetDayTranscript(convId, localDate, limit, offset),
      GetRangeTranscript: (convId, startDate, endDate, limit, offset) => wailsApp.GetRangeTranscript(convId, startDate, endDate, limit, offset),
      GetMessageContext: (msgId) => wailsApp.GetMessageContext(msgId),
      Search: (req) => wailsApp.Search(req),
      ListMedia: (req) => wailsApp.ListMedia(req),
      ListLinks: (req) => wailsApp.ListLinks(req),
      GetBlobPreviewDataURL: (sha, mime) => wailsApp.GetBlobPreviewDataURL(sha, mime),
      DetectLocalSignal: () => wailsApp.DetectLocalSignal(),
      ListSources: () => wailsApp.ListSources(),
      SyncLocalSignal: (dir, label) => wailsApp.SyncLocalSignal(dir, label),
      ImportArchive: (path, label, pass) => wailsApp.ImportArchive(path, label, pass),
      DeleteSource: (sourceId) => wailsApp.DeleteSource(sourceId),
      RebuildIndexes: () => wailsApp.RebuildIndexes(),
      EstimateExport: (req) => wailsApp.EstimateExport(req),
      ExportArchive: (req) => wailsApp.ExportArchive(req),
      PickDirectory: (title) => wailsApp.PickDirectory(title),
      PickArchiveFile: (title) => wailsApp.PickArchiveFile(title),
      GetUpdateSettings: () => wailsApp.GetUpdateSettings(),
      SetAutoUpdateEnabled: (enabled) => wailsApp.SetAutoUpdateEnabled(enabled),
      CheckForUpdates: (force) => wailsApp.CheckForUpdates(Boolean(force)),
      InstallUpdate: () => wailsApp.InstallUpdate(),
    };
    return cachedClient;
  }

  if (import.meta.env && import.meta.env.DEV && import.meta.env.VITE_ENABLE_MOCK === '1') {
    const mod = await import('./mockFixture.js');
    cachedClient = mod.createMockIPC();
    return cachedClient;
  }

  throw new IPCUnavailableError(
    'Desktop IPC bridge (window.go.app.App) is unavailable. Cuimhne must be launched as a native Wails desktop application.'
  );
}
