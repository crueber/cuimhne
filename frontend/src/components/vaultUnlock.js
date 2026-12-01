import { el, formatCount, formatVersionLabel, svgIcon } from '../lib/dom.js';

const SHIELD_PATH = 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z';
const EYE_PATH = 'M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z';
const EYE_OFF_PATH = 'M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94 M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19 M1 1l22 22';

/**
 * Renders the Vault Lock / Unlock / Create / Delete screen (spec §3.5).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderVaultUnlock({
  vaults,
  selectedVaultDir,
  appVersion,
  error,
  busy,
  mode, // 'unlock' | 'create' | 'confirm-delete'
  onSelectVault,
  onUnlock,
  onCreate,
  onOpenFolder,
  onDeleteVault,
  onSetMode,
}) {
  const activeVault = vaults.find((v) => v.dir === selectedVaultDir) || vaults[0] || null;
  let showPass = false;

  const brandRail = el(
    'aside',
    { className: 'unlock-brand-rail' },
    el(
      'div',
      { className: 'brand-lockup' },
      el('span', { className: 'brand-shield' }, svgIcon(SHIELD_PATH, 24)),
      'Cuimhne'
    ),
    el(
      'div',
      { className: 'sidebar-brand-row' },
      el(
        'span',
        { className: 'brand-lockup', style: 'font-size:13px;' },
        el('span', { className: 'brand-shield', style: 'width:20px;height:20px;' }, svgIcon(SHIELD_PATH, 18)),
        'Cuimhne'
      ),
      el('span', { className: 'version-pill' }, formatVersionLabel(appVersion))
    )
  );

  const cardChildren = [
    el(
      'div',
      { className: 'unlock-header' },
      el('div', { className: 'brand-shield', style: 'width:44px;height:44px;' }, svgIcon(SHIELD_PATH, 40)),
      el('h1', {}, 'Cuimhne'),
      el(
        'p',
        { className: 'unlock-subtitle' },
        activeVault
          ? `Encrypted Signal Archive · ${formatCount(activeVault.messageCountHint)} messages`
          : 'Encrypted Local Signal Archive'
      )
    ),
  ];

  if (error) {
    cardChildren.push(el('div', { className: 'error-banner', role: 'alert' }, error));
  }

  if (mode === 'create' || vaults.length === 0) {
    const nameInput = el('input', {
      type: 'text',
      className: 'input-box',
      id: 'create-vault-name',
      placeholder: 'Personal Archive',
      value: 'Personal Archive',
      autocomplete: 'off',
    });
    const passInput = el('input', {
      type: 'password',
      className: 'input-box',
      id: 'create-vault-pass',
      placeholder: 'Optional passphrase (leave blank for OS Keyring)',
      autocomplete: 'new-password',
    });

    const form = el(
      'form',
      {
        style: 'display:flex;flex-direction:column;gap:12px;',
        onSubmit: (e) => {
          e.preventDefault();
          onCreate(nameInput.value.trim() || 'Personal Archive', passInput.value);
        },
      },
      el('div', {}, el('label', { className: 'field-label', for: 'create-vault-name' }, 'Archive Name'), nameInput),
      el(
        'div',
        {},
        el('label', { className: 'field-label', for: 'create-vault-pass' }, 'UI Passphrase (Optional)'),
        passInput,
        el(
          'div',
          { style: 'font-size:11px;color:var(--text-muted);margin-top:4px;' },
          'If set, passphrase is required every time Cuimhne opens (Argon2id). Leave blank to store KEK in OS keyring.'
        )
      ),
      el('button', { type: 'submit', className: 'btn btn-primary btn-full', disabled: busy }, busy ? 'Creating…' : 'Create Encrypted Archive')
    );

    cardChildren.push(form);
    if (vaults.length > 0) {
      cardChildren.push(
        el(
          'div',
          { className: 'unlock-actions-row' },
          el('button', { type: 'button', className: 'btn-link', onClick: () => onSetMode('unlock') }, '← Back to Unlock')
        )
      );
    }
  } else if (mode === 'confirm-delete' && activeVault && !activeVault.isExternal) {
    cardChildren.push(
      el(
        'div',
        { className: 'error-banner' },
        `Permanently delete "${activeVault.name}" and all encrypted messages & blobs inside ${activeVault.dir}? This cannot be undone.`
      ),
      el(
        'div',
        { className: 'unlock-actions-row' },
        el('button', { type: 'button', className: 'btn btn-secondary', onClick: () => onSetMode('unlock') }, 'Cancel'),
        el(
          'button',
          {
            type: 'button',
            className: 'btn btn-danger',
            disabled: busy,
            onClick: () => onDeleteVault(activeVault.dir),
          },
          busy ? 'Deleting…' : 'Delete Archive Permanently'
        )
      )
    );
  } else if (activeVault) {
    const select = el(
      'select',
      {
        className: 'select-box',
        'aria-label': 'Select Archive',
        onChange: (e) => onSelectVault(e.target.value),
      },
      vaults.map((v) =>
        el(
          'option',
          { value: v.dir, selected: v.dir === activeVault.dir },
          v.name
        )
      )
    );

    const isPassMode = activeVault.keyMode === 'passphrase';
    const passInput = el('input', {
      type: 'password',
      className: 'input-box',
      id: 'unlock-passphrase',
      placeholder: 'Enter archive passphrase…',
      autocomplete: 'off',
      autofocus: isPassMode ? 'true' : null,
    });

    const eyeBtn = el(
      'button',
      {
        type: 'button',
        className: 'icon-btn password-toggle',
        'aria-label': 'Toggle passphrase visibility',
        onClick: () => {
          showPass = !showPass;
          passInput.type = showPass ? 'text' : 'password';
          eyeBtn.replaceChildren(svgIcon(showPass ? EYE_OFF_PATH : EYE_PATH, 16));
        },
      },
      svgIcon(EYE_PATH, 16)
    );

    const form = el(
      'form',
      {
        style: 'display:flex;flex-direction:column;gap:12px;',
        onSubmit: (e) => {
          e.preventDefault();
          onUnlock(activeVault.dir, isPassMode ? passInput.value : '');
        },
      },
      select,
      isPassMode
        ? el('div', { className: 'password-wrap' }, passInput, eyeBtn)
        : el(
            'div',
            { style: 'font-size:12px;color:var(--text-secondary);text-align:center;' },
            'Protected by OS Keyring (no passphrase required; in-app Lock closes the database, while any local process under your OS user can reopen it).'
          ),
      el('button', { type: 'submit', className: 'btn btn-primary btn-full', disabled: busy }, busy ? 'Unlocking…' : 'Unlock Archive')
    );

    const actionButtons = [
      el('button', { type: 'button', className: 'btn-link', onClick: () => onSetMode('create') }, 'Create New Archive'),
      el('button', { type: 'button', className: 'btn-link', onClick: onOpenFolder }, 'Open Another Folder…'),
    ];
    if (!activeVault.isExternal) {
      actionButtons.push(
        el(
          'button',
          {
            type: 'button',
            className: 'btn-link',
            style: 'color:var(--accent-danger);',
            onClick: () => onSetMode('confirm-delete'),
          },
          'Delete Archive'
        )
      );
    }

    cardChildren.push(form, el('div', { className: 'unlock-actions-row' }, actionButtons));
    if (activeVault.isExternal) {
      cardChildren.push(
        el(
          'div',
          { style: 'font-size:11px;color:var(--text-muted);text-align:center;' },
          'External archive folder: in-app deletion is disabled outside Cuimhne’s default vault directory. Remove it manually in your OS file manager if needed.'
        )
      );
    }
  }

  return el(
    'div',
    { className: 'unlock-shell' },
    brandRail,
    el('main', { className: 'unlock-stage' }, el('section', { className: 'unlock-card' }, cardChildren))
  );
}
