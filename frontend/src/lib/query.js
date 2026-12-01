/**
 * Pure query token helper matching Cuimhne's FTS5 filter chips:
 * has:file, has:link, from:me, plus free-text terms.
 */

/**
 * Parses a raw search string into structured filter flags and text terms.
 * @param {string} raw
 * @returns {{terms: string[], hasFile: boolean, hasLink: boolean, fromMe: boolean}}
 */
export function parseFilterTokens(raw) {
  const text = String(raw || '').trim();
  const out = { terms: [], hasFile: false, hasLink: false, fromMe: false };
  if (!text) return out;

  const tokens = text.match(/"[^"]+"|\S+/g) || [];
  for (const tok of tokens) {
    const low = tok.toLowerCase();
    if (low === 'has:file' || low === 'has:attachment') {
      out.hasFile = true;
    } else if (low === 'has:link') {
      out.hasLink = true;
    } else if (low === 'from:me') {
      out.fromMe = true;
    } else {
      out.terms.push(tok.replace(/^"|"$/g, ''));
    }
  }
  return out;
}

/**
 * Toggles a structured token (e.g. "has:file") cleanly inside a query string.
 * @param {string} raw
 * @param {string} token
 * @returns {string}
 */
export function toggleQueryToken(raw, token) {
  const lowTarget = token.toLowerCase();
  const parts = String(raw || '').trim().split(/\s+/).filter(Boolean);
  const exists = parts.some((p) => p.toLowerCase() === lowTarget);
  if (exists) {
    return parts.filter((p) => p.toLowerCase() !== lowTarget).join(' ');
  }
  return [...parts, token].join(' ');
}
