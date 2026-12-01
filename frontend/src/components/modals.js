import { attachModalFocusTrap, el, formatBytes, formatCount, svgIcon } from '../lib/dom.js';

const CLOSE_PATH = 'M18 6L6 18 M6 6l12 12';
const TRASH_PATH = 'M3 6h18 M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2 M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6';

export function formatRelativeSync(ms, nowMs = Date.now()) {
  if (!ms) return 'Never';
  const diffSec = Math.max(0, Math.floor((nowMs - ms) / 1000));
  if (diffSec < 60) return 'Just now';
  if (diffSec < 3600) {
    const mins = Math.floor(diffSec / 60);
    return `${mins} ${mins === 1 ? 'min' : 'mins'} ago`;
  }
  if (diffSec < 86400) {
    const hours = Math.floor(diffSec / 3600);
    return `${hours} ${hours === 1 ? 'hour' : 'hours'} ago`;
  }
  return new Date(ms).toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
}

/**
 * Renders the Data Sources & Signal Sync modal (spec §3.4) including
 * explicit Delete Source confirmation and Rebuild Indexes maintenance.
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderSyncModal({
  signalStatus,
  sources,
  syncProgress,
  syncBusy,
  banner,
  confirmDeleteSourceId,
  importPassphraseMode,
  pendingImportPath,
  updateSettings,
  updateInfo,
  updateBusy,
  onClose,
  onSyncNow,
  onPickImportFile,
  onPickImportFolder,
  onConfirmImportWithPassphrase,
  onCancelImportPassphrase,
  onRequestDeleteSource,
  onConfirmDeleteSource,
  onCancelDeleteSource,
  onRebuildIndexes,
  onToggleAutoUpdate,
  onCheckUpdates,
  onInstallUpdate,
}) {
  const ks = (signalStatus && signalStatus.keychainStatus) || 'unavailable';
  const ksLabel =
    ks === 'unlocked'
      ? 'Unlocked'
      : ks === 'legacy'
        ? 'Legacy Key'
        : ks === 'locked'
          ? 'Locked / Prompt Needed'
          : 'Not Found';

  const latestSignalSource = (sources || []).find((s) => s.sourceType === 'signal_desktop');

  const sourceNodes =
    !sources || sources.length === 0
      ? [el('div', { style: 'font-size:12px;color:var(--text-muted);' }, 'No synced sources or imported archives yet.')]
      : sources.map((src) => {
          const isConfirming = confirmDeleteSourceId === src.id;
          return el(
            'div',
            { className: 'source-row' },
            el(
              'div',
              { style: 'min-width:0;flex:1;' },
              el('div', { style: 'font-weight:600;font-size:13px;' }, `${src.label} — ${formatCount(src.messageCount)} msgs`),
              el(
                'div',
                { style: 'font-size:11px;color:var(--text-muted);' },
                `${src.osPlatform} · ${src.sourceType} · Synced ${formatRelativeSync(src.lastSyncedAt)}`
              )
            ),
            isConfirming
              ? el(
                  'div',
                  { style: 'display:flex;gap:6px;flex-shrink:0;' },
                  el(
                    'button',
                    { type: 'button', className: 'btn btn-secondary', style: 'padding:4px 8px;font-size:11px;', onClick: onCancelDeleteSource },
                    'Cancel'
                  ),
                  el(
                    'button',
                    {
                      type: 'button',
                      className: 'btn btn-danger',
                      style: 'padding:4px 8px;font-size:11px;',
                      disabled: syncBusy,
                      onClick: () => onConfirmDeleteSource(src.id),
                    },
                    'Confirm Delete'
                  )
                )
              : el(
                  'button',
                  {
                    type: 'button',
                    className: 'icon-btn',
                    title: `Delete source "${src.label}" and its source-owned messages`,
                    'aria-label': `Delete source ${src.label}`,
                    onClick: () => onRequestDeleteSource(src.id),
                  },
                  svgIcon(TRASH_PATH, 14)
                )
          );
        });

  const modalChildren = [
    el(
      'div',
      { className: 'modal-header' },
      el('h2', {}, 'Data Sources & Signal Sync'),
      el('button', { type: 'button', className: 'icon-btn', 'aria-label': 'Close modal', onClick: onClose }, svgIcon(CLOSE_PATH, 18))
    ),
  ];

  if (banner) {
    const cls = banner.kind === 'error' ? 'error-banner' : banner.kind === 'warning' ? 'warn-banner' : 'success-banner';
    modalChildren.push(el('div', { className: cls, role: 'status' }, banner.text));
  }

  modalChildren.push(
    el(
      'section',
      { className: 'modal-section' },
      el('h3', {}, 'Local Signal Desktop'),
      el(
        'div',
        { className: 'status-kv' },
        el('span', { className: 'status-k' }, 'Detected path:'),
        el('span', { className: 'mono', style: 'word-break:break-all;' }, (signalStatus && signalStatus.detectedPath) || 'Not detected'),
        el('span', { className: 'status-k' }, 'Keychain status:'),
        el('span', {}, el('span', { className: `status-dot ${ks}` }), ksLabel),
        el('span', { className: 'status-k' }, 'Last synced:'),
        el('span', {}, formatRelativeSync(latestSignalSource && latestSignalSource.lastSyncedAt))
      ),
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-primary btn-full',
          disabled: syncBusy || !(signalStatus && signalStatus.found),
          onClick: onSyncNow,
        },
        syncBusy ? 'Syncing…' : 'Sync Now'
      ),
      syncProgress
        ? el(
            'div',
            { style: 'display:flex;flex-direction:column;gap:6px;' },
            el('div', { style: 'font-size:12px;color:var(--text-secondary);' }, `${syncProgress.stage} (${syncProgress.percent || 0}%)`),
            el('div', { className: 'progress-track' }, el('div', { className: 'progress-fill', style: `width:${syncProgress.percent || 0}%;` }))
          )
        : null
    )
  );

  const importSectionChildren = [el('h3', {}, 'Loaded Archives'), ...sourceNodes];

  if (importPassphraseMode && pendingImportPath) {
    const passIn = el('input', {
      type: 'password',
      className: 'input-box',
      placeholder: 'Enter .cuimhne bundle passphrase…',
      autofocus: 'true',
    });
    importSectionChildren.push(
      el(
        'form',
        {
          style: 'display:flex;flex-direction:column;gap:8px;padding-top:6px;',
          onSubmit: (e) => {
            e.preventDefault();
            onConfirmImportWithPassphrase(pendingImportPath, passIn.value);
          },
        },
        el('div', { style: 'font-size:12px;color:var(--text-secondary);' }, `Unlock bundle: ${pendingImportPath}`),
        passIn,
        el(
          'div',
          { style: 'display:flex;justify-content:flex-end;gap:8px;' },
          el('button', { type: 'button', className: 'btn btn-secondary', onClick: onCancelImportPassphrase }, 'Cancel'),
          el('button', { type: 'submit', className: 'btn btn-primary', disabled: syncBusy }, 'Import Bundle')
        )
      )
    );
  } else {
    importSectionChildren.push(
      el(
        'div',
        { style: 'display:grid;grid-template-columns:1fr 1fr;gap:8px;' },
        el('button', { type: 'button', className: 'dropzone-btn', disabled: syncBusy, onClick: onPickImportFolder }, '+ Import Signal Export Folder'),
        el('button', { type: 'button', className: 'dropzone-btn', disabled: syncBusy, onClick: onPickImportFile }, '+ Import File (.jsonl / .cuimhne / .html / .txt)')
      )
    );
  }

  modalChildren.push(el('section', { className: 'modal-section' }, importSectionChildren));

  const autoEnabled = updateSettings ? Boolean(updateSettings.autoUpdateEnabled) : true;
  const curVer = (updateSettings && updateSettings.currentVersion) || 'dev';
  let updateStatusLine = `Current version: ${curVer}`;
  if (updateInfo && updateInfo.updateAvailable) {
    updateStatusLine = `Update available: ${updateInfo.latestVersion} (current: ${curVer})`;
  } else if (updateInfo && updateInfo.latestVersion) {
    updateStatusLine = `Up to date (${curVer}; latest release: ${updateInfo.latestVersion})`;
  }
  const updateControls = [
    el(
      'button',
      { type: 'button', className: 'btn btn-secondary', disabled: Boolean(updateBusy), onClick: () => onCheckUpdates && onCheckUpdates() },
      updateBusy ? 'Checking…' : 'Check Now'
    ),
  ];
  if (updateInfo && updateInfo.updateAvailable && onInstallUpdate) {
    updateControls.push(
      el(
        'button',
        { type: 'button', className: 'btn btn-primary', disabled: Boolean(updateBusy), onClick: () => onInstallUpdate() },
        updateBusy ? 'Installing…' : `Download & Install ${updateInfo.latestVersion}`
      )
    );
  }
  modalChildren.push(
    el(
      'section',
      { className: 'modal-section' },
      el('h3', {}, 'Automatic Updates (GitHub Releases)'),
      el(
        'label',
        { style: 'display:flex;align-items:center;gap:8px;font-size:13px;cursor:pointer;' },
        el('input', {
          type: 'checkbox',
          checked: autoEnabled,
          disabled: Boolean(updateBusy),
          onChange: (e) => onToggleAutoUpdate && onToggleAutoUpdate(Boolean(e.target.checked)),
        }),
        'Check GitHub Releases once a day automatically (downloads are SHA-256 verified before install)'
      ),
      el(
        'div',
        { style: 'display:flex;align-items:center;justify-content:space-between;gap:10px;margin-top:8px;flex-wrap:wrap;' },
        el('span', { style: 'font-size:12px;color:var(--text-secondary);' }, updateStatusLine),
        el('div', { style: 'display:flex;gap:8px;' }, updateControls)
      )
    )
  );

  modalChildren.push(
    el(
      'div',
      { className: 'modal-footer', style: 'justify-content:space-between;' },
      el('button', { type: 'button', className: 'btn-link', disabled: syncBusy, onClick: onRebuildIndexes }, 'Rebuild FTS5 & Heatmap Indexes'),
      el('button', { type: 'button', className: 'btn btn-secondary', onClick: onClose }, 'Close')
    )
  );

  const backdrop = el(
    'div',
    {
      className: 'modal-backdrop',
      role: 'dialog',
      'aria-modal': 'true',
      'aria-label': 'Data Sources & Signal Sync',
      onClick: (e) => {
        if (e.target === e.currentTarget) onClose();
      },
    },
    el('div', { className: 'modal-card' }, modalChildren)
  );
  attachModalFocusTrap(backdrop, onClose);
  return backdrop;
}

/**
 * Renders the Export from Archive modal (spec §3.6).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderExportModal({
  activeContactTitle,
  exportState,
  estimate,
  busy,
  banner,
  onUpdateState,
  onBrowseDir,
  onRunExport,
  onClose,
}) {
  const formats = [
    { id: 'cuimhne', label: 'Encrypted Cuimhne Bundle (.cuimhne)' },
    { id: 'html', label: 'Readable HTML + Media' },
    { id: 'markdown', label: 'Markdown + Media' },
    { id: 'json', label: 'JSON (schema_version: 1)' },
  ];

  const destInput = el('input', {
    type: 'text',
    className: 'input-box mono',
    placeholder: 'Select destination directory…',
    value: exportState.destinationDir || '',
    onInput: (e) => onUpdateState({ destinationDir: e.target.value }, false),
  });

  // Keep bundle passphrase strictly inside the local input DOM node (never in module state).
  const bundlePassInput = el('input', {
    type: 'password',
    className: 'input-box',
    autocomplete: 'off',
    placeholder: 'Required passphrase to encrypt portable .cuimhne bundle',
  });

  const handleClose = () => {
    bundlePassInput.value = '';
    onClose();
  };

  const modalChildren = [
    el(
      'div',
      { className: 'modal-header' },
      el('h2', {}, 'Export from Archive'),
      el('button', { type: 'button', className: 'icon-btn', 'aria-label': 'Close modal', onClick: handleClose }, svgIcon(CLOSE_PATH, 18))
    ),
  ];

  if (banner) {
    const cls = banner.kind === 'error' ? 'error-banner' : banner.kind === 'warning' ? 'warn-banner' : 'success-banner';
    modalChildren.push(el('div', { className: cls, role: 'status' }, banner.text));
  }

  modalChildren.push(
    el(
      'div',
      {},
      el('div', { className: 'field-label' }, 'Scope'),
      el(
        'div',
        { className: 'scope-segment' },
        el(
          'button',
          {
            type: 'button',
            className: `scope-btn${exportState.scope === 'all' ? ' active' : ''}`,
            onClick: () => onUpdateState({ scope: 'all' }, true),
          },
          'All Chats'
        ),
        el(
          'button',
          {
            type: 'button',
            className: `scope-btn${exportState.scope === 'contact' ? ' active' : ''}`,
            disabled: !activeContactTitle,
            onClick: () => onUpdateState({ scope: 'contact' }, true),
          },
          activeContactTitle || 'Select Chat'
        ),
        el(
          'button',
          {
            type: 'button',
            className: `scope-btn${exportState.scope === 'date_range' ? ' active' : ''}`,
            onClick: () => onUpdateState({ scope: 'date_range' }, true),
          },
          'Date Range'
        )
      )
    )
  );

  if (exportState.scope === 'date_range') {
    modalChildren.push(
      el(
        'div',
        { style: 'display:grid;grid-template-columns:1fr 1fr;gap:8px;' },
        el(
          'div',
          {},
          el('label', { className: 'field-label' }, 'Start Date'),
          el('input', {
            type: 'date',
            className: 'input-box',
            value: exportState.startDate || '',
            onChange: (e) => onUpdateState({ startDate: e.target.value }, true),
          })
        ),
        el(
          'div',
          {},
          el('label', { className: 'field-label' }, 'End Date'),
          el('input', {
            type: 'date',
            className: 'input-box',
            value: exportState.endDate || '',
            onChange: (e) => onUpdateState({ endDate: e.target.value }, true),
          })
        )
      )
    );
  }

  modalChildren.push(
    el(
      'div',
      {},
      el('div', { className: 'field-label' }, 'Format'),
      el(
        'div',
        { className: 'format-radio-list' },
        formats.map((f) =>
          el(
            'label',
            { className: `format-option${exportState.format === f.id ? ' selected' : ''}` },
            el('input', {
              type: 'radio',
              name: 'export-format',
              value: f.id,
              checked: exportState.format === f.id,
              onChange: () => onUpdateState({ format: f.id }, false),
            }),
            f.label
          )
        )
      )
    )
  );

  if (exportState.format === 'cuimhne') {
    modalChildren.push(
      el(
        'div',
        {},
        el('label', { className: 'field-label' }, 'Bundle Passphrase'),
        bundlePassInput
      )
    );
  } else {
    modalChildren.push(
      el(
        'div',
        { className: 'warn-banner', role: 'note' },
        'Plaintext export: HTML, Markdown, and JSON files are written unencrypted on disk. Enable optional PII redaction below if sharing outside your machine.'
      ),
      el(
        'label',
        { className: 'toggle-row' },
        el('span', {}, 'Redact PII (pseudonymize names; scrub phone numbers, emails, and IDs)'),
        el('input', {
          type: 'checkbox',
          checked: Boolean(exportState.redactPII),
          onChange: (e) => onUpdateState({ redactPII: e.target.checked }, false),
        })
      )
    );
  }

  const sizeLabel = estimate
    ? `${formatCount(estimate.messageCount)} msgs · ${formatBytes(estimate.attachmentSizeBytes)}`
    : 'Estimating…';

  modalChildren.push(
    el(
      'label',
      { className: 'toggle-row' },
      el('span', {}, `Include decrypted attachments (${sizeLabel})`),
      el('input', {
        type: 'checkbox',
        checked: Boolean(exportState.includeAttachments),
        onChange: (e) => onUpdateState({ includeAttachments: e.target.checked }, false),
      })
    ),
    el(
      'div',
      {},
      el('label', { className: 'field-label' }, 'Destination Folder'),
      el(
        'div',
        { className: 'path-picker-row' },
        destInput,
        el('button', { type: 'button', className: 'btn btn-secondary', onClick: onBrowseDir }, 'Browse…')
      )
    ),
    el(
      'div',
      { className: 'modal-footer' },
      el('button', { type: 'button', className: 'btn btn-secondary', onClick: handleClose }, 'Cancel'),
      el(
        'button',
        {
          type: 'button',
          className: 'btn btn-primary',
          disabled: busy || !exportState.destinationDir,
          onClick: async () => {
            const pass = bundlePassInput.value;
            bundlePassInput.value = '';
            await onRunExport(pass);
          },
        },
        busy ? 'Exporting…' : 'Export Archive'
      )
    )
  );

  const backdrop = el(
    'div',
    {
      className: 'modal-backdrop',
      role: 'dialog',
      'aria-modal': 'true',
      'aria-label': 'Export from Archive',
      onClick: (e) => {
        if (e.target === e.currentTarget) handleClose();
      },
    },
    el('div', { className: 'modal-card' }, modalChildren)
  );
  attachModalFocusTrap(backdrop, handleClose);
  return backdrop;
}
