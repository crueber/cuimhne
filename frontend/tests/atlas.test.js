import test from 'node:test';
import assert from 'node:assert/strict';

import { buildYearGrid, computeIntelligentAverage, intensityLevel, normalizeDateRange, summarizeDateRange, textIntensityLevel } from '../src/lib/heatmap.js';
import { parseFilterTokens, toggleQueryToken } from '../src/lib/query.js';
import { formatBytes, formatCompactChars, splitHighlightRuns } from '../src/lib/dom.js';

test('buildYearGrid produces complete 2026 calendar matrix and month labels', () => {
  const grid = buildYearGrid(2026, { '2026-10-14': 84, '2026-01-01': 12 }, null, { hitMode: true });
  assert.ok(grid.weeks.length >= 52 && grid.weeks.length <= 54);
  assert.equal(grid.monthLabels.length, 12);
  assert.equal(grid.total, 96);
  assert.equal(grid.maxCount, 84);

  const flat = grid.weeks.flat().filter((c) => c.inYear);
  assert.equal(flat.length, 365);

  const oct14 = flat.find((c) => c.date === '2026-10-14');
  assert.ok(oct14);
  assert.equal(oct14.count, 84);
  assert.equal(oct14.level, 4);
});

test('text-volume heatmap weights few long messages higher than many short messages and resists outliers', () => {
  // Baseline active days (~1,000 chars avg) + one extreme 150,000-char outlier day.
  const dayCounts = {
    '2026-01-05': 25, // 25 tiny "ok" messages = 250 chars
    '2026-01-06': 10,
    '2026-01-07': 10,
    '2026-01-08': 10,
    '2026-01-09': 10,
    '2026-01-10': 10,
    '2026-01-11': 10,
    '2026-01-12': 10,
    '2026-01-13': 2,  // only 2 messages, but really long = 4,500 chars!
    '2026-01-14': 3,  // extreme 150,000-char paste outlier
    '2026-01-15': 2,  // attachment-only day (0 chars, 2 msgs)
  };
  const dayChars = {
    '2026-01-05': 250,
    '2026-01-06': 1000,
    '2026-01-07': 1100,
    '2026-01-08': 950,
    '2026-01-09': 1200,
    '2026-01-10': 1050,
    '2026-01-11': 900,
    '2026-01-12': 1150,
    '2026-01-13': 4500,
    '2026-01-14': 150000,
    '2026-01-15': 0,
  };

  const grid = buildYearGrid(2026, dayCounts, dayChars, { hitMode: false });
  const byDate = new Map(grid.weeks.flat().filter((c) => c.inYear).map((c) => [c.date, c]));

  // Winsorized average stays near typical ~1,500 chars instead of being blown up to ~16,000 by the 150k outlier.
  assert.ok(grid.avgCharsPerDay < 2500, `expected outlier-resistant average < 2500, got ${grid.avgCharsPerDay}`);

  // 2 really long messages (4,500 chars) MUST glow brightest (level 4),
  // whereas 25 tiny messages (250 chars) stay low (level 1).
  assert.equal(byDate.get('2026-01-13').level, 4);
  assert.equal(byDate.get('2026-01-05').level, 1);

  // Attachment-only day still shows subtle level 1 so it does not vanish.
  assert.equal(byDate.get('2026-01-15').level, 1);

  // Sanity-check helpers directly.
  assert.equal(computeIntelligentAverage([]), 0);
  assert.equal(textIntensityLevel(0, 0, 1000, 10), 0);
  assert.equal(formatCompactChars(4820), '4.8K chars');
});

test('intensityLevel buckets counts cleanly into 0..4', () => {
  assert.equal(intensityLevel(0, 100), 0);
  assert.equal(intensityLevel(10, 100), 1);
  assert.equal(intensityLevel(40, 100), 2);
  assert.equal(intensityLevel(70, 100), 3);
  assert.equal(intensityLevel(100, 100), 4);
});

test('parseFilterTokens and toggleQueryToken handle structured Signal search tokens', () => {
  const parsed = parseFilterTokens('spreadsheet has:file from:me "tax return"');
  assert.equal(parsed.hasFile, true);
  assert.equal(parsed.hasLink, false);
  assert.equal(parsed.fromMe, true);
  assert.deepEqual(parsed.terms, ['spreadsheet', 'tax return']);

  const added = toggleQueryToken('spreadsheet', 'has:file');
  assert.equal(added, 'spreadsheet has:file');
  const removed = toggleQueryToken(added, 'has:file');
  assert.equal(removed, 'spreadsheet');
});

test('splitHighlightRuns treats untrusted HTML/XSS strings strictly as literal text runs', () => {
  const payload = '<script>alert("spreadsheet")</script> review';
  const runs = splitHighlightRuns(payload, ['spreadsheet']);
  assert.equal(runs.length, 3);
  assert.equal(runs[0].text, '<script>alert("');
  assert.equal(runs[0].match, false);
  assert.equal(runs[1].text, 'spreadsheet');
  assert.equal(runs[1].match, true);
  assert.equal(runs[2].text, '")</script> review');
  assert.equal(runs[2].match, false);
});

test('formatBytes formats sizes cleanly', () => {
  assert.equal(formatBytes(512), '512 B');
  assert.equal(formatBytes(870400), '850 KB');
  assert.equal(formatBytes(4718592), '4.5 MB');
});

test('normalizeDateRange and summarizeDateRange handle forward and reverse drag swaths', () => {
  assert.deepEqual(normalizeDateRange('2026-10-18', '2026-10-10'), {
    start: '2026-10-10',
    end: '2026-10-18',
  });
  const stats = summarizeDateRange(
    { '2026-10-09': 5, '2026-10-10': 3, '2026-10-14': 7, '2026-10-20': 10 },
    { '2026-10-09': 500, '2026-10-10': 1200, '2026-10-14': 4800, '2026-10-20': 9000 },
    '2026-10-18',
    '2026-10-10'
  );
  assert.equal(stats.days, 9);
  assert.equal(stats.messages, 10);
  assert.equal(stats.chars, 6000);
});
