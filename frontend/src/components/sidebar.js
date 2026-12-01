import { el, formatCount, formatVersionLabel, initials, svgIcon } from '../lib/dom.js';
export { formatVersionLabel };

const SEARCH_PATH = 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z M21 21l-4.35-4.35';
const ALL_CHATS_PATH = 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z';
const SYNC_PATH = 'M23 4v6h-6 M1 20v-6h6 M3.51 9a9 9 0 0 1 14.85-3.36L23 10 M1 14l4.64 4.36A9 9 0 0 0 20.49 15';
const EXPORT_PATH = 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4 M7 10l5 5 5-5 M12 15V3';
const LOCK_PATH = 'M19 11H5a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7a2 2 0 0 0-2-2z M7 11V7a5 5 0 0 1 10 0v4';
const COLLAPSE_PATH = 'M15 18l-6-6 6-6';

/**
 * Renders the left Chat Histories sidebar (spec §3.1 & §3.7).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderSidebar({
  conversations,
  selectedConversationId,
  allChatsMode,
  contactFilter,
  collapsed,
  appVersion,
  onToggleCollapse,
  onSelectAllChats,
  onSelectConversation,
  onContactFilterChange,
  onOpenSync,
  onOpenExport,
  onLock,
}) {
  const filterInput = el('input', {
    type: 'search',
    className: 'input-box',
    placeholder: 'Search contacts…',
    'aria-label': 'Filter contacts',
    value: contactFilter,
    onInput: (e) => onContactFilterChange(e.target.value),
  });

  const listNodes =
    conversations.length === 0
      ? [
          el(
            'div',
            { className: 'empty-state', style: 'padding:24px 12px;font-size:12px;' },
            contactFilter ? 'No matching contacts.' : 'No chat histories yet. Click Sync to import Signal Desktop.'
          ),
        ]
      : conversations.map((conv) => {
          const isActive = !allChatsMode && conv.id === selectedConversationId;
          return el(
            'button',
            {
              type: 'button',
              className: `contact-item${isActive ? ' active' : ''}`,
              'aria-current': isActive ? 'true' : null,
              onClick: () => onSelectConversation(conv.id),
            },
            el('span', { className: 'avatar', 'aria-hidden': 'true' }, initials(conv.title)),
            el(
              'span',
              { className: 'contact-meta' },
              el('div', { className: 'contact-name' }, conv.title),
              el('div', { className: 'contact-count' }, `${formatCount(conv.messageCount)} msgs`)
            ),
            isActive ? el('span', { className: 'active-dot', 'aria-hidden': 'true' }) : null
          );
        });

  return el(
    'aside',
    { className: `sidebar${collapsed ? ' collapsed' : ''}`, 'aria-label': 'Chat Histories' },
    el(
      'div',
      { className: 'sidebar-top' },
      el(
        'div',
        { className: 'sidebar-top-row' },
        el(
          'button',
          {
            type: 'button',
            className: `all-chats-btn${allChatsMode ? ' active' : ''}`,
            onClick: onSelectAllChats,
          },
          svgIcon(ALL_CHATS_PATH, 15),
          'All Chats'
        ),
        el(
          'button',
          {
            type: 'button',
            className: 'icon-btn',
            title: 'Collapse sidebar (Ctrl+B)',
            'aria-label': 'Collapse sidebar',
            onClick: onToggleCollapse,
          },
          svgIcon(COLLAPSE_PATH, 16)
        )
      ),
      el('div', { className: 'search-input-wrap' }, svgIcon(SEARCH_PATH, 14), filterInput)
    ),
    el('div', { className: 'sidebar-section-label' }, 'Chat Histories'),
    el('nav', { className: 'contact-list' }, listNodes),
    el(
      'div',
      { className: 'sidebar-footer' },
      el(
        'div',
        { className: 'sidebar-tools' },
        el(
          'button',
          { type: 'button', className: 'tool-btn', title: 'Data Sources & Signal Sync', onClick: onOpenSync },
          svgIcon(SYNC_PATH, 13),
          'Sync'
        ),
        el(
          'button',
          { type: 'button', className: 'tool-btn', title: 'Export from Archive', onClick: onOpenExport },
          svgIcon(EXPORT_PATH, 13),
          'Export'
        ),
        el(
          'button',
          { type: 'button', className: 'tool-btn', title: 'Lock Vault', onClick: onLock },
          svgIcon(LOCK_PATH, 13),
          'Lock'
        )
      ),
      el(
        'div',
        { className: 'sidebar-brand-row' },
        el('span', { style: 'font-weight:600;color:var(--text-primary);' }, 'Activity Atlas'),
        el('span', { className: 'version-pill' }, formatVersionLabel(appVersion))
      )
    )
  );
}
