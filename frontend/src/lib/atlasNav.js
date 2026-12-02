/**
 * Navigation state helpers for switching conversations, All Chats scope, and years
 * so switching users always lands on that person's most recent active history.
 */

/**
 * Updates conversation/All-Chats scope and clears stale date/range/hour selections
 * from the previously viewed conversation.
 */
export function applyConversationSwitch(state, { allChatsMode, conversationId }) {
  state.allChatsMode = Boolean(allChatsMode);
  if (typeof conversationId === 'string') {
    state.selectedConversationId = conversationId;
  }
  state.selectedDate = '';
  state.rangeStart = '';
  state.rangeEnd = '';
  state.activeHour = -1;
}

/**
 * Resolves the target year for a conversation/scope refresh.
 * When jumpToLatest is true (e.g. switching contacts or unlocking a vault),
 * always chooses the latest available year rather than carrying over an older year.
 */
export function resolveTargetYear(years, currentYear, { jumpToLatest = false, fallbackYear = new Date().getFullYear() } = {}) {
  const list = Array.isArray(years) && years.length > 0 ? years : [fallbackYear];
  if (jumpToLatest || !list.includes(currentYear)) {
    return list[list.length - 1];
  }
  return currentYear;
}

/**
 * Resolves the target active date within selectedYear.
 * When jumpToLatest is true or currentDate is empty / outside selectedYear,
 * prefers latestActiveDate (when in selectedYear), then the latest active day
 * in heatmapDays, falling back to Jan 1 of selectedYear.
 */
export function resolveTargetDate({ selectedYear, currentDate, latestActiveDate, heatmapDays, jumpToLatest = false }) {
  const yearPrefix = `${selectedYear}-`;
  if (!jumpToLatest && currentDate && currentDate.startsWith(yearPrefix)) {
    return currentDate;
  }
  if (latestActiveDate && latestActiveDate.startsWith(yearPrefix)) {
    return latestActiveDate;
  }
  const activeDates = Object.keys(heatmapDays || {})
    .filter((d) => d.startsWith(yearPrefix))
    .sort();
  if (activeDates.length > 0) {
    return activeDates[activeDates.length - 1];
  }
  return `${selectedYear}-01-01`;
}
