import test from 'node:test';
import assert from 'node:assert/strict';
import { applyConversationSwitch, resolveTargetDate, resolveTargetYear } from '../src/lib/atlasNav.js';

test('applyConversationSwitch clears stale date, range, and hour selections when switching users', () => {
  const state = {
    allChatsMode: false,
    selectedConversationId: 'conv-alice',
    selectedYear: 2024,
    selectedDate: '2024-03-10',
    rangeStart: '2024-03-08',
    rangeEnd: '2024-03-12',
    activeHour: 15,
  };

  applyConversationSwitch(state, { allChatsMode: false, conversationId: 'conv-bob' });

  assert.equal(state.allChatsMode, false);
  assert.equal(state.selectedConversationId, 'conv-bob');
  assert.equal(state.selectedDate, '');
  assert.equal(state.rangeStart, '');
  assert.equal(state.rangeEnd, '');
  assert.equal(state.activeHour, -1);
});

test('switching conversations jumps to the newly selected user latest active year and date', () => {
  // Previously viewing Alice on 2024-03-10; Bob has history across 2024-2026 ending 2026-11-28.
  const targetYear = resolveTargetYear([2024, 2025, 2026], 2024, { jumpToLatest: true });
  assert.equal(targetYear, 2026);

  const targetDate = resolveTargetDate({
    selectedYear: targetYear,
    currentDate: '2026-12-01',
    latestActiveDate: '2026-11-28',
    heatmapDays: { '2026-09-01': 2, '2026-11-28': 5 },
    jumpToLatest: true,
  });
  assert.equal(targetDate, '2026-11-28');
});

test('switching to a user whose last message was earlier in the same year lands on their latest active day', () => {
  // Previously viewing Alice on 2026-12-01; Carol last messaged on 2026-10-14.
  const targetYear = resolveTargetYear([2025, 2026], 2026, { jumpToLatest: true });
  assert.equal(targetYear, 2026);

  const targetDate = resolveTargetDate({
    selectedYear: targetYear,
    currentDate: '',
    latestActiveDate: '2026-10-14',
    heatmapDays: { '2026-04-02': 1, '2026-10-14': 4 },
    jumpToLatest: true,
  });
  assert.equal(targetDate, '2026-10-14');
});

test('explicitly selecting an older year keeps that year and picks its latest active day', () => {
  const targetYear = resolveTargetYear([2024, 2025, 2026], 2024, { jumpToLatest: false });
  assert.equal(targetYear, 2024);

  const targetDate = resolveTargetDate({
    selectedYear: targetYear,
    currentDate: '',
    latestActiveDate: '2026-11-28',
    heatmapDays: { '2024-02-11': 3, '2024-08-19': 7 },
    jumpToLatest: false,
  });
  assert.equal(targetDate, '2024-08-19');
});
