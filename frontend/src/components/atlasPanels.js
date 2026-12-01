import { el, formatCount, formatLongDate, initials, svgIcon } from '../lib/dom.js';
import { renderTranscript } from './transcript.js';
import { renderSearchResults } from './searchResults.js';
import { renderLinksGallery, renderMediaGallery } from './mediaGallery.js';

const SEARCH_PATH = 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z M21 21l-4.35-4.35';
const MENU_PATH = 'M3 12h18 M3 6h18 M3 18h18';

export function renderTopbar({
  state,
  conv,
  searchOn,
  onExpandSidebar,
  onSelectYear,
  onSearchInput,
  onClearSearch,
}) {
  const searchInput = el('input', {
    type: 'text',
    id: 'global-search-input',
    className: 'input-box',
    placeholder: 'Search messages…',
    'aria-label': 'Search messages',
    value: state.searchQuery,
    onInput: (e) => onSearchInput(e.target.value),
  });

  const headingTitle =
    searchOn && state.allChatsMode
      ? `Search Results: "${state.searchQuery.trim()}"`
      : state.allChatsMode
        ? 'All Chats'
        : (conv && conv.title) || 'Cuimhne Activity Atlas';

  return el(
    'header',
    { className: 'topbar' },
    el(
      'div',
      { className: 'topbar-left' },
      state.sidebarCollapsed
        ? el(
            'button',
            {
              type: 'button',
              className: 'icon-btn',
              title: 'Expand sidebar (Ctrl+B)',
              'aria-label': 'Expand sidebar',
              onClick: onExpandSidebar,
            },
            svgIcon(MENU_PATH, 18)
          )
        : null,
      !state.allChatsMode && conv ? el('span', { className: 'avatar', 'aria-hidden': 'true' }, initials(conv.title)) : null,
      el('h1', { className: 'topbar-title' }, headingTitle)
    ),
    el(
      'div',
      { className: 'topbar-controls' },
      el(
        'div',
        { className: 'year-tabs', role: 'tablist', 'aria-label': 'Select Year' },
        state.years.map((yr) =>
          el(
            'button',
            {
              type: 'button',
              role: 'tab',
              'aria-selected': yr === state.selectedYear ? 'true' : 'false',
              className: `year-tab${yr === state.selectedYear ? ' active' : ''}`,
              onClick: () => onSelectYear(yr),
            },
            String(yr)
          )
        )
      ),
      el(
        'div',
        { className: 'search-input-wrap global-search-box' },
        svgIcon(SEARCH_PATH, 14),
        searchInput,
        state.searchQuery
          ? el(
              'button',
              {
                type: 'button',
                className: 'clear-search-btn',
                'aria-label': 'Clear search',
                onClick: onClearSearch,
              },
              '×'
            )
          : null
      )
    )
  );
}

export function renderBottomHeader({ state, searchOn, onSelectTab, onClearRange }) {
  if (searchOn) {
    const total = (state.searchResponse && state.searchResponse.totalMatches) || 0;
    return el(
      'div',
      { className: 'panel-tabs-bar' },
      el('div', { className: 'panel-date-heading' }, `SEARCH RESULTS — ${total} matches`)
    );
  }

  const hasRange = Boolean(state.rangeStart && state.rangeEnd && state.rangeStart !== state.rangeEnd);
  return el(
    'div',
    { className: 'panel-tabs-bar' },
    el(
      'div',
      { className: 'segmented-tabs', role: 'tablist', 'aria-label': 'Conversation views' },
      [
        { id: 'transcript', label: 'Transcript' },
        { id: 'media', label: 'Media & Files' },
        { id: 'links', label: 'Links' },
      ].map((tab) =>
        el(
          'button',
          {
            type: 'button',
            role: 'tab',
            'aria-selected': state.activeTab === tab.id ? 'true' : 'false',
            className: `seg-tab${state.activeTab === tab.id ? ' active' : ''}`,
            onClick: () => onSelectTab(tab.id),
          },
          tab.label
        )
      )
    ),
    state.activeTab === 'transcript' && hasRange
      ? el(
          'div',
          { style: 'display:flex;align-items:center;gap:8px;' },
          el(
            'div',
            { className: 'panel-date-heading' },
            `TRANSCRIPT — ${state.rangeStart} → ${state.rangeEnd} (${formatCount(state.transcript.totalDayMessages)} MSGS)`
          ),
          el(
            'button',
            {
              type: 'button',
              className: 'chip',
              style: 'padding:2px 8px;font-size:11px;',
              onClick: onClearRange,
            },
            'Clear range ×'
          )
        )
      : state.activeTab === 'transcript' && state.selectedDate
        ? el('div', { className: 'panel-date-heading' }, `TRANSCRIPT — ${formatLongDate(state.selectedDate)}`)
        : null
  );
}

export function renderBottomBody({
  state,
  searchOn,
  previewCache,
  onLoadPreview,
  onSelectHour,
  onLoadMore,
  onJumpToContext,
  onClearRange,
}) {
  if (searchOn) {
    return renderSearchResults({
      searchResponse: state.searchResponse,
      allChatsMode: state.allChatsMode,
      onJumpToContext,
    });
  }
  if (state.activeTab === 'transcript') {
    return renderTranscript({
      transcript: state.transcript,
      activeHour: state.activeHour,
      previewCache,
      loadingMore: state.loadingMoreTranscript,
      onLoadPreview,
      onSelectHour,
      onLoadMore,
    });
  }
  if (state.activeTab === 'media') {
    return renderMediaGallery({
      items: state.mediaItems,
      rangeStart: state.rangeStart,
      rangeEnd: state.rangeEnd,
      previewCache,
      onLoadPreview,
      onViewInChat: onJumpToContext,
      onClearRange,
    });
  }
  return renderLinksGallery({
    items: state.linkItems,
    rangeStart: state.rangeStart,
    rangeEnd: state.rangeEnd,
    onViewInChat: onJumpToContext,
    onClearRange,
  });
}
