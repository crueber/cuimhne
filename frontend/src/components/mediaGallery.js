import { el, formatBytes, formatLongDate, formatYearMonth } from '../lib/dom.js';

function classifyBadge(fileName, mimeType) {
  const name = String(fileName || '').toLowerCase();
  const mime = String(mimeType || '').toLowerCase();
  if (mime.includes('pdf') || name.endsWith('.pdf')) return { label: 'PDF', cls: 'pdf' };
  if (mime.includes('sheet') || name.endsWith('.xlsx') || name.endsWith('.csv')) return { label: 'XLSX', cls: 'sheet' };
  if (name.endsWith('.docx') || name.endsWith('.doc')) return { label: 'DOC', cls: '' };
  if (mime.startsWith('video/')) return { label: 'VIDEO', cls: '' };
  if (mime.startsWith('audio/')) return { label: 'AUDIO', cls: '' };
  return { label: 'FILE', cls: '' };
}

/**
 * Renders the month-grouped Media & Files gallery (spec §3.3).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderMediaGallery({ items, rangeStart, rangeEnd, previewCache, onLoadPreview, onViewInChat, onClearRange }) {
  const container = el('div', { className: 'gallery-scroll' });

  if (rangeStart && rangeEnd) {
    container.appendChild(
      el(
        'div',
        { className: 'filter-chips-bar' },
        el('span', { className: 'chip active mono' }, `Filtered: ${rangeStart} → ${rangeEnd}`),
        el('button', { type: 'button', className: 'chip', onClick: onClearRange }, 'Clear date filter ×')
      )
    );
  }

  if (!items || items.length === 0) {
    container.appendChild(
      el(
        'div',
        { className: 'empty-state' },
        el('div', { style: 'font-weight:600;color:var(--text-primary);' }, 'No media or files in this view'),
        el('div', { style: 'font-size:12px;' }, 'Click a day or Shift+Click two days on the heatmap to cross-filter shared attachments.')
      )
    );
    return container;
  }

  // Group newest-first by YYYY-MM.
  const groups = new Map();
  for (const item of items) {
    const key = item.yearMonth || 'Other';
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(item);
  }

  for (const [ym, groupItems] of groups.entries()) {
    const grid = el('div', { className: 'media-grid' });
    for (const item of groupItems) {
      const isImg = /^image\/(jpeg|jpg|png|webp|gif)$/i.test(item.mimeType || '');
      const previewBox = el('div', { className: 'media-preview-box' });

      if (isImg) {
        const cached = previewCache.get(item.sha256);
        if (cached) {
          previewBox.appendChild(el('img', { src: cached, alt: item.fileName }));
        } else {
          previewBox.appendChild(el('span', { className: 'file-type-badge' }, 'IMG'));
          onLoadPreview(item.sha256, item.mimeType, (dataUrl) => {
            previewBox.replaceChildren(el('img', { src: dataUrl, alt: item.fileName }));
          });
        }
      } else {
        const badge = classifyBadge(item.fileName, item.mimeType);
        previewBox.appendChild(el('span', { className: `file-type-badge ${badge.cls}` }, badge.label));
      }

      grid.appendChild(
        el(
          'article',
          { className: 'media-card' },
          previewBox,
          el('div', { className: 'media-filename', title: item.fileName }, item.fileName || 'Attachment'),
          el(
            'div',
            { className: 'media-meta-row' },
            el('span', {}, formatBytes(item.sizeBytes)),
            el('span', {}, item.localDate || '')
          ),
          el(
            'button',
            {
              type: 'button',
              className: 'media-view-chat-btn',
              onClick: () => onViewInChat(item.messageId, item.conversationId),
            },
            'View in chat'
          )
        )
      );
    }
    container.appendChild(el('section', {}, el('h3', { className: 'month-heading' }, formatYearMonth(ym)), grid));
  }

  return container;
}

/**
 * Renders the month-grouped Links tab (spec §3.3).
 * URLs are strictly displayed as inert text (zero outbound prefetch or auto-navigation).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderLinksGallery({ items, rangeStart, rangeEnd, onViewInChat, onClearRange }) {
  const container = el('div', { className: 'gallery-scroll' });

  if (rangeStart && rangeEnd) {
    container.appendChild(
      el(
        'div',
        { className: 'filter-chips-bar' },
        el('span', { className: 'chip active mono' }, `Filtered: ${rangeStart} → ${rangeEnd}`),
        el('button', { type: 'button', className: 'chip', onClick: onClearRange }, 'Clear date filter ×')
      )
    );
  }

  if (!items || items.length === 0) {
    container.appendChild(
      el(
        'div',
        { className: 'empty-state' },
        el('div', { style: 'font-weight:600;color:var(--text-primary);' }, 'No shared links in this view'),
        el('div', { style: 'font-size:12px;' }, 'Links extracted from messages appear here offline without fetching external previews.')
      )
    );
    return container;
  }

  const groups = new Map();
  for (const item of items) {
    const key = item.yearMonth || 'Other';
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(item);
  }

  for (const [ym, groupItems] of groups.entries()) {
    const list = el('div', { className: 'link-list' });
    for (const item of groupItems) {
      const copyBtn = el(
        'button',
        {
          type: 'button',
          className: 'btn btn-secondary',
          style: 'padding:5px 10px;font-size:12px;',
          onClick: () => {
            if (navigator.clipboard && navigator.clipboard.writeText) {
              navigator.clipboard.writeText(item.url).then(() => {
                copyBtn.textContent = 'Copied';
                setTimeout(() => {
                  copyBtn.textContent = 'Copy';
                }, 1200);
              });
            }
          },
        },
        'Copy'
      );

      list.appendChild(
        el(
          'article',
          { className: 'link-card' },
          el(
            'div',
            { style: 'min-width:0;flex:1;' },
            el('div', { className: 'link-url' }, item.url),
            el('div', { className: 'link-snippet' }, `${item.senderName} · ${formatLongDate(item.localDate)}`),
            el('div', { className: 'link-snippet' }, item.snippet)
          ),
          el(
            'div',
            { style: 'display:flex;gap:6px;flex-shrink:0;' },
            copyBtn,
            el(
              'button',
              {
                type: 'button',
                className: 'jump-btn',
                onClick: () => onViewInChat(item.messageId, item.conversationId),
              },
              'View in chat'
            )
          )
        )
      );
    }
    container.appendChild(el('section', {}, el('h3', { className: 'month-heading' }, formatYearMonth(ym)), list));
  }

  return container;
}
