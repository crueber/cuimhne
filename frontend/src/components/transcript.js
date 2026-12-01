import { el, formatBytes, formatCount, formatLongDate, formatTime, initials, svgIcon } from '../lib/dom.js';

const FILE_PATH = 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z M14 2v6h6';

/**
 * Renders the chronological Transcript pane (single day or multi-day dragged swath)
 * + right-edge 24h Scrubber (spec §3.1).
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderTranscript({
  transcript,
  activeHour,
  previewCache,
  onLoadPreview,
  onSelectHour,
  onLoadMore,
  loadingMore,
}) {
  const messages = (transcript && transcript.messages) || [];
  const hourlyCounts = (transcript && transcript.hourlyCounts) || new Array(24).fill(0);
  const anchorId = (transcript && transcript.anchorMessageId) || 0;
  const totalMessages = (transcript && transcript.totalDayMessages) || messages.length;
  const isMultiDay = Boolean(transcript && transcript.endDate && transcript.endDate !== transcript.localDate);

  const stream = el('div', { className: 'transcript-stream', role: 'log', 'aria-label': 'Message transcript' });

  if (messages.length === 0) {
    stream.appendChild(
      el(
        'div',
        { className: 'empty-state' },
        el(
          'div',
          { style: 'font-weight:600;color:var(--text-primary);' },
          isMultiDay ? 'No messages in this date range' : 'No messages on this date'
        ),
        el(
          'div',
          { style: 'font-size:12px;' },
          'Click any highlighted cell or click and drag across a swath of days on the 52-week heatmap above.'
        )
      )
    );
  } else {
    let lastSender = '';
    let lastDate = '';
    for (const msg of messages) {
      if (isMultiDay && msg.localDate !== lastDate) {
        lastDate = msg.localDate;
        lastSender = '';
        stream.appendChild(
          el('div', { className: 'transcript-day-divider', dataset: { date: msg.localDate } }, formatLongDate(msg.localDate))
        );
      }

      const showSender = !msg.isOutgoing && msg.senderName !== lastSender;
      lastSender = msg.isOutgoing ? '__self__' : msg.senderName;

      const attNodes = [];
      for (const att of msg.attachments || []) {
        const isImg = /^image\/(jpeg|jpg|png|webp|gif)$/i.test(att.mimeType || '');
        if (isImg) {
          const imgHolder = el('div', { className: 'att-chip' }, svgIcon(FILE_PATH, 13), att.fileName);
          const cached = previewCache.get(att.sha256);
          if (cached) {
            imgHolder.replaceChildren(el('img', { className: 'att-thumb', src: cached, alt: att.fileName }));
          } else {
            onLoadPreview(att.sha256, att.mimeType, (dataUrl) => {
              imgHolder.replaceChildren(el('img', { className: 'att-thumb', src: dataUrl, alt: att.fileName }));
            });
          }
          attNodes.push(imgHolder);
        } else {
          attNodes.push(
            el(
              'div',
              { className: 'att-chip' },
              svgIcon(FILE_PATH, 13),
              el('span', {}, att.fileName || 'Attachment'),
              att.sizeBytes ? el('span', { className: 'mono', style: 'color:var(--text-muted);font-size:11px;' }, formatBytes(att.sizeBytes)) : null
            )
          );
        }
      }

      const row = el(
        'article',
        {
          className: `msg-row${msg.isOutgoing ? ' outgoing' : ''}${anchorId === msg.id ? ' anchor-pulse' : ''}`,
          dataset: { msgId: msg.id, hour: msg.localHour },
        },
        showSender ? el('div', { className: 'msg-sender' }, msg.senderName) : null,
        el(
          'div',
          { className: 'msg-line' },
          !msg.isOutgoing ? el('span', { className: 'avatar sm', 'aria-hidden': 'true' }, initials(msg.senderName)) : null,
          el(
            'div',
            { className: 'msg-bubble' },
            msg.body ? el('span', {}, msg.body) : null,
            attNodes.length > 0 ? el('div', { className: 'msg-attachments' }, attNodes) : null
          ),
          el('time', { className: 'msg-time' }, formatTime(msg.sentAtMs))
        )
      );
      stream.appendChild(row);
    }

    if (totalMessages > messages.length && onLoadMore) {
      const remaining = totalMessages - messages.length;
      stream.appendChild(
        el(
          'div',
          { style: 'display:flex;justify-content:center;padding:12px 0;' },
          el(
            'button',
            {
              type: 'button',
              className: 'btn btn-secondary',
              disabled: Boolean(loadingMore),
              onClick: onLoadMore,
            },
            loadingMore
              ? 'Loading more…'
              : `Load more messages (${formatCount(remaining)} remaining)`
          )
        )
      );
    }
  }

  // Right-edge 24-hour activity histogram scrubber.
  const maxHour = Math.max(1, ...hourlyCounts);
  const scrubber = el('aside', { className: 'scrubber-rail', 'aria-label': '24-hour activity scrubber' });

  for (let hr = 0; hr < 24; hr += 1) {
    const cnt = hourlyCounts[hr] || 0;
    const pct = cnt > 0 ? Math.max(12, Math.round((cnt / maxHour) * 100)) : 4;
    const label = `${String(hr).padStart(2, '0')}:00`;
    const isActive = activeHour === hr;

    scrubber.appendChild(
      el(
        'button',
        {
          type: 'button',
          className: `scrubber-hour-btn${isActive ? ' active' : ''}`,
          title: `${label} — ${cnt} messages`,
          'aria-label': `Jump to ${label} (${cnt} messages)`,
          onClick: () => {
            onSelectHour(hr);
            const target = stream.querySelector(`[data-hour="${hr}"]`);
            if (target) {
              target.scrollIntoView({ behavior: 'smooth', block: 'start' });
            }
          },
        },
        el('span', { className: 'scrubber-label' }, hr % 2 === 0 || isActive ? label : ''),
        el(
          'span',
          { className: 'scrubber-bar-track' },
          el('span', {
            className: 'scrubber-bar-fill',
            style: `width:${pct}%;opacity:${cnt > 0 ? 1 : 0.25};`,
          })
        )
      )
    );
  }

  if (anchorId) {
    queueMicrotask(() => {
      const target = stream.querySelector(`[data-msg-id="${anchorId}"]`);
      if (target) target.scrollIntoView({ behavior: 'smooth', block: 'center' });
    });
  }

  return el('div', { className: 'transcript-layout' }, stream, scrubber);
}
