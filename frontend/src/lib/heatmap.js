/**
 * Pure 52/53-week Activity Atlas calendar grid builder with intelligent
 * text-volume averaging (Winsorized P90-clamped active-day mean).
 * Zero DOM dependencies so it can be deterministically unit-tested in Node.
 */

const MONTH_NAMES = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/**
 * Formats year/month/day into YYYY-MM-DD.
 * @param {number} year
 * @param {number} monthZeroIndexed
 * @param {number} day
 * @returns {string}
 */
export function toISODate(year, monthZeroIndexed, day) {
  const m = String(monthZeroIndexed + 1).padStart(2, '0');
  const d = String(day).padStart(2, '0');
  return `${year}-${m}-${d}`;
}

/**
 * Linear 0..4 intensity bucket (used for Search Hit Map density).
 * @param {number} count
 * @param {number} maxCount
 * @returns {number}
 */
export function intensityLevel(count, maxCount) {
  if (!count || count <= 0) return 0;
  if (!maxCount || maxCount <= 1) return 4;
  const ratio = count / maxCount;
  if (ratio <= 0.25) return 1;
  if (ratio <= 0.5) return 2;
  if (ratio <= 0.75) return 3;
  return 4;
}

/**
 * Computes an outlier-resistant Winsorized mean over positive active-day values.
 * Values above the 90th percentile are clamped to P90 before averaging so one
 * mega-paste day never compresses normal rich conversations down to level 1.
 * @param {number[]} positiveValues
 * @returns {number}
 */
export function computeIntelligentAverage(positiveValues) {
  const vals = (positiveValues || []).filter((v) => Number.isFinite(v) && v > 0).sort((a, b) => a - b);
  if (vals.length === 0) return 0;
  if (vals.length <= 2) {
    return vals.reduce((sum, v) => sum + v, 0) / vals.length;
  }

  // 90th percentile cap (nearest-rank index).
  const p90Idx = Math.min(vals.length - 1, Math.floor((vals.length - 1) * 0.9));
  const cap = vals[p90Idx];

  let sum = 0;
  for (const v of vals) {
    sum += v > cap ? cap : v;
  }
  return sum / vals.length;
}

/**
 * Maps a day's full text volume (characters) to heatmap intensity 0..4 relative
 * to the conversation's intelligent average active day.
 * - Attachment-only active days (msgCount > 0, charCount == 0) receive level 1.
 * - Sparse single-day histories scale sensibly against absolute text thresholds.
 * @param {number} charCount
 * @param {number} msgCount
 * @param {number} intelligentAvg
 * @param {number} activeDayCount
 * @returns {number}
 */
export function textIntensityLevel(charCount, msgCount, intelligentAvg, activeDayCount) {
  const chars = Number(charCount || 0);
  const msgs = Number(msgCount || 0);
  if (chars <= 0) {
    return msgs > 0 ? 1 : 0;
  }
  if (activeDayCount <= 1 || !intelligentAvg || intelligentAvg <= 0) {
    if (chars >= 1000) return 4;
    if (chars >= 250) return 3;
    if (chars >= 60) return 2;
    return 1;
  }

  const ratio = chars / intelligentAvg;
  if (ratio < 0.45) return 1;
  if (ratio < 1.0) return 2;
  if (ratio < 2.0) return 3;
  return 4;
}

/**
 * Builds the 7-row (Sun..Sat) x N-week column matrix for a calendar year.
 * In normal activity mode (hitMode=false), intensity is based on full daily text
 * volume (`dayChars`) scored against the intelligent Winsorized active-day average.
 * In Search Hit Map mode (hitMode=true), intensity reflects search hit density.
 *
 * @param {number} year
 * @param {Record<string, number>} dayCounts
 * @param {Record<string, number>|null} [dayChars]
 * @param {{hitMode?: boolean}} [options]
 * @returns {{
 *   weeks: Array<Array<{date: string, inYear: boolean, count: number, chars: number, level: number}>>,
 *   monthLabels: Array<{weekIndex: number, label: string}>,
 *   maxCount: number,
 *   total: number,
 *   totalChars: number,
 *   avgCharsPerDay: number,
 *   activeDays: number
 * }}
 */
export function buildYearGrid(year, dayCounts = {}, dayChars = null, options = {}) {
  const hitMode = Boolean(options && options.hitMode);
  const useTextVolume = !hitMode && dayChars !== null && dayChars !== undefined;

  const jan1 = new Date(Date.UTC(year, 0, 1));
  const dec31 = new Date(Date.UTC(year, 11, 31));

  // Rewind to Sunday on or before Jan 1.
  const start = new Date(jan1);
  start.setUTCDate(start.getUTCDate() - start.getUTCDay());

  // Advance to Saturday on or after Dec 31.
  const end = new Date(dec31);
  end.setUTCDate(end.getUTCDate() + (6 - end.getUTCDay()));

  let maxCount = 0;
  let total = 0;
  let totalChars = 0;
  const activeTextValues = [];

  const yearPrefix = `${year}-`;
  for (const [k, v] of Object.entries(dayCounts || {})) {
    if (k.startsWith(yearPrefix) && v > 0) {
      total += v;
      if (v > maxCount) maxCount = v;
    }
  }
  if (useTextVolume) {
    for (const [k, ch] of Object.entries(dayChars || {})) {
      if (k.startsWith(yearPrefix) && ch > 0) {
        totalChars += ch;
        activeTextValues.push(ch);
      }
    }
  }

  const avgCharsPerDay = useTextVolume ? computeIntelligentAverage(activeTextValues) : 0;
  const activeDays = activeTextValues.length;

  const weeks = [];
  const monthLabels = [];
  let lastMonth = -1;

  const cursor = new Date(start);
  let weekIdx = 0;
  while (cursor <= end) {
    const col = [];
    for (let dow = 0; dow < 7; dow += 1) {
      const y = cursor.getUTCFullYear();
      const m = cursor.getUTCMonth();
      const d = cursor.getUTCDate();
      const iso = toISODate(y, m, d);
      const inYear = y === year;
      const count = inYear ? Number((dayCounts && dayCounts[iso]) || 0) : 0;
      const chars = inYear && useTextVolume ? Number((dayChars && dayChars[iso]) || 0) : 0;

      if (inYear && m !== lastMonth && d <= 7) {
        monthLabels.push({ weekIndex: weekIdx, label: MONTH_NAMES[m] });
        lastMonth = m;
      }

      let level = 0;
      if (inYear) {
        level = useTextVolume
          ? textIntensityLevel(chars, count, avgCharsPerDay, activeDays)
          : intensityLevel(count, maxCount);
      }

      col.push({
        date: iso,
        inYear,
        count,
        chars,
        level,
      });
      cursor.setUTCDate(cursor.getUTCDate() + 1);
    }
    weeks.push(col);
    weekIdx += 1;
  }

  return { weeks, monthLabels, maxCount, total, totalChars, avgCharsPerDay, activeDays };
}

/**
 * Orders two ISO YYYY-MM-DD dates chronologically so drag direction doesn't matter.
 * @param {string} a
 * @param {string} b
 * @returns {{start: string, end: string}}
 */
export function normalizeDateRange(a, b) {
  if (!a) return { start: b || '', end: b || '' };
  if (!b) return { start: a, end: a };
  return a <= b ? { start: a, end: b } : { start: b, end: a };
}

/**
 * Summarizes calendar day span, total messages, and total characters inside [startDate, endDate].
 * @param {Record<string, number>} dayCounts
 * @param {Record<string, number>} dayChars
 * @param {string} startDate
 * @param {string} endDate
 * @returns {{days: number, messages: number, chars: number}}
 */
export function summarizeDateRange(dayCounts, dayChars, startDate, endDate) {
  if (!startDate || !endDate) return { days: 0, messages: 0, chars: 0 };
  const { start, end } = normalizeDateRange(startDate, endDate);
  const [sy, sm, sd] = start.split('-').map(Number);
  const [ey, em, ed] = end.split('-').map(Number);
  const msPerDay = 86400000;
  const spanDays = Math.max(1, Math.round((Date.UTC(ey, em - 1, ed) - Date.UTC(sy, sm - 1, sd)) / msPerDay) + 1);

  let messages = 0;
  for (const [k, v] of Object.entries(dayCounts || {})) {
    if (k >= start && k <= end) messages += Number(v || 0);
  }
  let chars = 0;
  for (const [k, v] of Object.entries(dayChars || {})) {
    if (k >= start && k <= end) chars += Number(v || 0);
  }
  return { days: spanDays, messages, chars };
}
