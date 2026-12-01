import { el, formatCompactChars, formatCount, formatLongDate } from '../lib/dom.js';
import { buildYearGrid, normalizeDateRange, summarizeDateRange } from '../lib/heatmap.js';

/**
 * Renders the 52-Week Activity Heatmap (weighted by full daily text volume via
 * intelligent averaging) & Search Hit Map (spec §3.1, §3.2, §3.7).
 * Supports single-click (one day), click-and-drag across a swath of days, and
 * Shift+Click to extend a date range directly into the Transcript / Media / Links panes.
 * @param {object} props
 * @returns {HTMLElement}
 */
export function renderHeatmap({
  year,
  dayCounts,
  dayChars,
  selectedDate,
  rangeStart,
  rangeEnd,
  hitMode,
  searchSummary,
  onSelectDate,
  onSelectRange,
}) {
  const { weeks, monthLabels, total, totalChars, avgCharsPerDay } = buildYearGrid(
    year,
    dayCounts,
    hitMode ? null : dayChars || {},
    { hitMode }
  );
  const weekCount = weeks.length;

  const monthRow = el('div', {
    className: 'heatmap-months',
    style: `grid-template-columns: repeat(${weekCount}, minmax(9px, 1fr));`,
  });
  const labelByWeek = new Map(monthLabels.map((m) => [m.weekIndex, m.label]));
  for (let w = 0; w < weekCount; w += 1) {
    monthRow.appendChild(el('span', { className: 'heatmap-month-label' }, labelByWeek.get(w) || ''));
  }

  const cellsGrid = el('div', {
    className: 'heatmap-cells',
    role: 'grid',
    'aria-label': hitMode ? `${year} Search Hit Map` : `${year} Text Volume Heatmap — click or drag to select days`,
    style: `grid-template-columns: repeat(${weekCount}, minmax(9px, 1fr));`,
  });

  const cellButtons = [];
  let isDragging = false;
  let dragAnchor = '';
  let dragCurrent = '';
  let suppressNextClick = false;

  function applyLiveDragVisual(a, b) {
    const { start, end } = normalizeDateRange(a, b);
    for (const btn of cellButtons) {
      const d = btn.dataset.date;
      const inSwath = d >= start && d <= end;
      btn.classList.toggle('in-range', inSwath);
      btn.classList.toggle('range-endpoint', d === start || d === end);
    }
  }

  function finishDrag() {
    if (!isDragging) return;
    isDragging = false;
    window.removeEventListener('pointerup', finishDrag);
    window.removeEventListener('pointercancel', finishDrag);
    cellsGrid.classList.remove('dragging');

    const { start, end } = normalizeDateRange(dragAnchor, dragCurrent);
    suppressNextClick = true;
    setTimeout(() => {
      suppressNextClick = false;
    }, 0);

    if (start && end && start !== end && onSelectRange) {
      onSelectRange(start, end);
    } else if (start && onSelectDate) {
      onSelectDate(start);
    }
  }

  const hasMultiDayRange = Boolean(rangeStart && rangeEnd && rangeStart !== rangeEnd);

  for (let w = 0; w < weekCount; w += 1) {
    for (let dow = 0; dow < 7; dow += 1) {
      const cell = weeks[w][dow];
      if (!cell.inYear) {
        cellsGrid.appendChild(el('span', { className: 'heat-cell outside', 'aria-hidden': 'true' }));
        continue;
      }
      const clsPrefix = hitMode ? 'hit' : 'lvl';
      const isSelected = !hasMultiDayRange && cell.date === selectedDate;
      const inRange = Boolean(hasMultiDayRange && cell.date >= rangeStart && cell.date <= rangeEnd);
      const isEndpoint = Boolean(hasMultiDayRange && (cell.date === rangeStart || cell.date === rangeEnd));
      const label = hitMode
        ? `${formatLongDate(cell.date)}: ${formatCount(cell.count)} matches`
        : `${formatLongDate(cell.date)}: ${formatCount(cell.chars)} chars · ${formatCount(cell.count)} messages`;

      const btn = el('button', {
        type: 'button',
        className: `heat-cell ${clsPrefix}-${cell.level}${isSelected ? ' selected' : ''}${inRange ? ' in-range' : ''}${isEndpoint ? ' range-endpoint' : ''}`,
        title: label,
        'aria-label': label,
        dataset: { date: cell.date, index: cellButtons.length },
        onPointerdown: (e) => {
          if (e.button !== 0) return;
          if (e.shiftKey && selectedDate && onSelectRange) {
            e.preventDefault();
            const { start, end } = normalizeDateRange(selectedDate, cell.date);
            suppressNextClick = true;
            setTimeout(() => {
              suppressNextClick = false;
            }, 0);
            onSelectRange(start, end);
            return;
          }
          e.preventDefault();
          isDragging = true;
          dragAnchor = cell.date;
          dragCurrent = cell.date;
          cellsGrid.classList.add('dragging');
          applyLiveDragVisual(dragAnchor, dragCurrent);
          window.addEventListener('pointerup', finishDrag);
          window.addEventListener('pointercancel', finishDrag);
        },
        onPointerenter: () => {
          if (!isDragging) return;
          if (dragCurrent !== cell.date) {
            dragCurrent = cell.date;
            applyLiveDragVisual(dragAnchor, dragCurrent);
          }
        },
        onClick: (e) => {
          // Pointer drag already committed selection; keep onClick for keyboard Enter/Space activation.
          if (suppressNextClick) return;
          if (e.shiftKey && selectedDate && onSelectRange) {
            const { start, end } = normalizeDateRange(selectedDate, cell.date);
            onSelectRange(start, end);
          } else {
            onSelectDate(cell.date);
          }
        },
        onKeydown: (e) => {
          const idx = Number(btn.dataset.index);
          let next = -1;
          if (e.key === 'ArrowRight') next = idx + 7;
          else if (e.key === 'ArrowLeft') next = idx - 7;
          else if (e.key === 'ArrowDown') next = idx + 1;
          else if (e.key === 'ArrowUp') next = idx - 1;
          if (next >= 0 && next < cellButtons.length) {
            e.preventDefault();
            cellButtons[next].focus();
          }
        },
      });
      cellButtons.push(btn);
      cellsGrid.appendChild(btn);
    }
  }

  const weekdays = el(
    'div',
    { className: 'heatmap-weekdays', 'aria-hidden': 'true' },
    el('span', {}, ''),
    el('span', {}, ''),
    el('span', {}, 'Mon'),
    el('span', {}, ''),
    el('span', {}, 'Wed'),
    el('span', {}, ''),
    el('span', {}, 'Fri'),
    el('span', {}, '')
  );

  const selectedDayCount = selectedDate ? Number((dayCounts && dayCounts[selectedDate]) || 0) : 0;
  const selectedDayChars = selectedDate ? Number((dayChars && dayChars[selectedDate]) || 0) : 0;

  let summaryNode;
  if (hitMode && searchSummary) {
    const subText =
      searchSummary.contacts > 1
        ? ` across ${formatCount(searchSummary.contacts)} contacts, ${formatCount(searchSummary.days)} days`
        : ` across ${formatCount(searchSummary.days)} days`;
    summaryNode = el(
      'div',
      {},
      el('span', { className: 'heatmap-summary-main', style: 'color:var(--accent-amber);' }, `${formatCount(searchSummary.total)} matches`),
      el('span', { className: 'heatmap-summary-sub' }, subText)
    );
  } else if (hasMultiDayRange) {
    const rangeStats = summarizeDateRange(dayCounts, dayChars, rangeStart, rangeEnd);
    summaryNode = el(
      'div',
      {},
      el(
        'span',
        { className: 'heatmap-summary-main mono', style: 'color:var(--accent-cyan);' },
        `${rangeStart} → ${rangeEnd} (${rangeStats.days} days)`
      ),
      el(
        'span',
        { className: 'heatmap-summary-sub' },
        `${formatCompactChars(rangeStats.chars)} (${formatCount(rangeStats.messages)} msgs)`
      )
    );
  } else {
    const avgNote = avgCharsPerDay > 0 ? ` · avg ${formatCompactChars(Math.round(avgCharsPerDay))}/active day` : '';
    summaryNode = el(
      'div',
      {},
      el(
        'span',
        { className: 'heatmap-summary-main mono' },
        `${formatCompactChars(totalChars)} · ${formatCount(total)} msgs in ${year}${avgNote}`
      ),
      selectedDate
        ? el(
            'span',
            { className: 'heatmap-summary-sub' },
            `${formatLongDate(selectedDate)}: ${formatCompactChars(selectedDayChars)} (${formatCount(selectedDayCount)} msgs)`
          )
        : null
    );
  }

  const legendVars = hitMode
    ? ['var(--hit-0)', 'var(--hit-1)', 'var(--hit-2)', 'var(--hit-3)', 'var(--hit-4)']
    : ['var(--heat-0)', 'var(--heat-1)', 'var(--heat-2)', 'var(--heat-3)', 'var(--heat-4)'];

  const legend = el(
    'div',
    { className: 'heatmap-legend', 'aria-hidden': 'true' },
    'Less',
    legendVars.map((c) => el('span', { className: 'legend-swatch', style: `background:${c};` })),
    'More'
  );

  return el(
    'section',
    { className: 'heatmap-card' },
    el(
      'div',
      { className: 'heatmap-scroll' },
      el('div', { className: 'heatmap-grid-wrap' }, weekdays, el('div', { className: 'heatmap-weeks-area' }, monthRow, cellsGrid))
    ),
    el('div', { className: 'heatmap-footer' }, summaryNode, legend)
  );
}
