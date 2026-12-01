import { el, formatLongDate, formatTime, initials, renderHighlightedText, svgIcon } from '../lib/dom.js';

const FILE_PATH = 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z M14 2v6h6';

/**
 * Renders the Search Mode filter chips bar (spec §3.2).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderSearchFilterChips({
  activeContactTitle,
  allChatsMode,
  parsedTokens,
  yearSpanLabel,
  onClearContactScope,
  onSetAllChats,
  onToggleToken,
}) {
  return el(
    'div',
    { className: 'filter-chips-bar', role: 'toolbar', 'aria-label': 'Search filters' },
    !allChatsMode && activeContactTitle
      ? el(
          'button',
          {
            type: 'button',
            className: 'chip active',
            onClick: onClearContactScope,
            title: 'Remove contact scope and search All Chats',
          },
          `In: ${activeContactTitle}`,
          el('span', { 'aria-hidden': 'true' }, '×')
        )
      : null,
    el(
      'button',
      {
        type: 'button',
        className: `chip${allChatsMode ? ' active' : ''}`,
        onClick: onSetAllChats,
      },
      'All Chats'
    ),
    el(
      'button',
      {
        type: 'button',
        className: `chip${parsedTokens.hasFile ? ' active' : ''}`,
        onClick: () => onToggleToken('has:file'),
      },
      'Has Attachment'
    ),
    el(
      'button',
      {
        type: 'button',
        className: `chip${parsedTokens.hasLink ? ' active' : ''}`,
        onClick: () => onToggleToken('has:link'),
      },
      'Has Link'
    ),
    el(
      'button',
      {
        type: 'button',
        className: `chip${parsedTokens.fromMe ? ' active' : ''}`,
        onClick: () => onToggleToken('from:me'),
      },
      'From Me'
    ),
    yearSpanLabel ? el('span', { className: 'chip mono' }, yearSpanLabel) : null
  );
}

/**
 * Renders grouped FTS5 search hits with safe highlighted snippets & Jump to context (spec §3.2 & §3.7).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderSearchResults({ searchResponse, allChatsMode, onJumpToContext }) {
  const hits = (searchResponse && searchResponse.hits) || [];
  const terms = (searchResponse && searchResponse.terms) || [];

  const list = el('div', { className: 'search-results-list' });
  if (hits.length === 0) {
    list.appendChild(
      el(
        'div',
        { className: 'empty-state' },
        el('div', { style: 'font-weight:600;color:var(--text-primary);' }, 'No matching messages'),
        el('div', { style: 'font-size:12px;' }, 'Try broadening your query or switching scope to All Chats.')
      )
    );
    return list;
  }

  for (const hit of hits) {
    const headerLabel = allChatsMode
      ? `${hit.conversationTitle} · ${formatLongDate(hit.localDate)}`
      : formatLongDate(hit.localDate);

    const snippetEl = el('div', { className: 'search-hit-snippet' });
    snippetEl.appendChild(renderHighlightedText(hit.body || '', terms));

    const attChips = (hit.attachments || []).map((att) => {
      const chip = el('span', { className: 'att-chip' }, svgIcon(FILE_PATH, 12));
      chip.appendChild(renderHighlightedText(att.fileName, terms));
      return chip;
    });

    list.appendChild(
      el(
        'article',
        { className: 'search-hit-card' },
        el(
          'div',
          { className: 'search-hit-header' },
          el('span', { className: 'search-hit-date' }, headerLabel),
          el(
            'button',
            {
              type: 'button',
              className: 'jump-btn',
              onClick: () => onJumpToContext(hit.messageId, hit.conversationId),
            },
            'Jump to context →'
          )
        ),
        el(
          'div',
          { className: 'search-hit-body' },
          el('span', { className: 'avatar sm', 'aria-hidden': 'true' }, initials(hit.senderName)),
          el(
            'div',
            { style: 'flex:1;min-width:0;display:flex;flex-direction:column;gap:4px;' },
            el(
              'div',
              { style: 'font-size:12px;color:var(--text-secondary);' },
              `${hit.senderName} · ${formatTime(hit.sentAtMs)}`
            ),
            snippetEl,
            attChips.length > 0 ? el('div', { style: 'display:flex;flex-wrap:wrap;gap:6px;margin-top:2px;' }, attChips) : null
          )
        )
      )
    );
  }

  return list;
}
