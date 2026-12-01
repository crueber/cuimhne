/**
 * Safe DOM creation helpers.
 * Untrusted Signal message bodies, contact names, and filenames are ALWAYS
 * inserted via textContent / createTextNode — NEVER via innerHTML.
 */

const SAFE_SRC_RE = /^(?:data:image\/(?:png|jpeg|webp|gif);base64,[A-Za-z0-9+/=]+|blob:|\/|\.\/|\.\.\/)/i;
const SAFE_HREF_RE = /^(?:#|\/|\.\/|\.\.\/)/;

export function formatVersionLabel(appVersion) {
  const raw = String(appVersion || '').trim();
  if (!raw) return 'v0.1.0';
  if (raw.toLowerCase() === 'dev') return 'dev';
  return `v${raw.replace(/^v+/i, '')}`;
}

/**
 * Creates a DOM element with safe attributes and children.
 * Rejects non-function on* attributes and unsafe href/src URL schemes.
 * @param {string} tag
 * @param {Record<string, any>} [attrs]
 * @param {...(Node|string|number|null|undefined|false)} children
 * @returns {HTMLElement}
 */
export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, val] of Object.entries(attrs || {})) {
    if (val === null || val === undefined || val === false) continue;
    if (key === 'className') {
      node.className = String(val);
    } else if (key === 'dataset' && typeof val === 'object') {
      for (const [dk, dv] of Object.entries(val)) {
        if (dv !== undefined && dv !== null) node.dataset[dk] = String(dv);
      }
    } else if (key.startsWith('on')) {
      if (typeof val === 'function') {
        node.addEventListener(key.slice(2).toLowerCase(), val);
      }
      // Never fall through to setAttribute for on* keys (prevents inline handler injection).
    } else if (key === 'src') {
      const s = String(val).trim();
      if (SAFE_SRC_RE.test(s)) {
        node.setAttribute('src', s);
      }
    } else if (key === 'href') {
      const s = String(val).trim();
      if (SAFE_HREF_RE.test(s)) {
        node.setAttribute('href', s);
      }
    } else if (key === 'checked' || key === 'disabled' || key === 'selected' || key === 'readOnly') {
      node[key] = Boolean(val);
    } else if (key === 'value') {
      node.value = String(val);
    } else {
      node.setAttribute(key, String(val));
    }
  }
  for (const child of children.flat()) {
    if (child === null || child === undefined || child === false) continue;
    if (child instanceof Node) {
      node.appendChild(child);
    } else {
      node.appendChild(document.createTextNode(String(child)));
    }
  }
  return node;
}

/**
 * Attaches keyboard focus trapping (Tab/Shift+Tab) and Escape-to-close on a modal container.
 * @param {HTMLElement} modalBackdrop
 * @param {() => void} onClose
 */
export function attachModalFocusTrap(modalBackdrop, onClose) {
  modalBackdrop.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      if (onClose) onClose();
      return;
    }
    if (e.key !== 'Tab') return;
    const focusable = Array.from(
      modalBackdrop.querySelectorAll('button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])')
    );
    if (focusable.length === 0) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  });
}

/**
 * Creates an inline SVG element from static, trusted icon path strings.
 * @param {string} pathD
 * @param {number} [size]
 * @returns {SVGSVGElement}
 */
export function svgIcon(pathD, size = 16) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('width', String(size));
  svg.setAttribute('height', String(size));
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '2');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  svg.setAttribute('aria-hidden', 'true');
  const p = document.createElementNS(ns, 'path');
  p.setAttribute('d', pathD);
  svg.appendChild(p);
  return svg;
}

/**
 * Splits text into safe text/highlight runs without using innerHTML.
 * @param {string} text
 * @param {string[]} terms
 * @returns {Array<{text: string, match: boolean}>}
 */
export function splitHighlightRuns(text, terms) {
  const source = String(text || '');
  const cleanTerms = (terms || [])
    .map((t) => String(t || '').trim())
    .filter((t) => t.length > 0);
  if (!source || cleanTerms.length === 0) {
    return [{ text: source, match: false }];
  }
  const escaped = cleanTerms.map((t) => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
  const re = new RegExp(`(${escaped.join('|')})`, 'gi');
  const parts = source.split(re);
  const runs = [];
  for (let i = 0; i < parts.length; i += 1) {
    const part = parts[i];
    if (!part) continue;
    runs.push({ text: part, match: i % 2 === 1 });
  }
  return runs;
}

/**
 * Renders highlighted text into a DocumentFragment using strictly safe text nodes.
 * @param {string} text
 * @param {string[]} terms
 * @returns {DocumentFragment}
 */
export function renderHighlightedText(text, terms) {
  const frag = document.createDocumentFragment();
  for (const run of splitHighlightRuns(text, terms)) {
    if (run.match) {
      const m = document.createElement('mark');
      m.className = 'hit-mark';
      m.textContent = run.text;
      frag.appendChild(m);
    } else {
      frag.appendChild(document.createTextNode(run.text));
    }
  }
  return frag;
}

/**
 * Formats integer counts with locale separators (e.g. 14,208).
 * @param {number} n
 * @returns {string}
 */
export function formatCount(n) {
  return Number(n || 0).toLocaleString('en-US');
}

/**
 * Formats character counts compactly (e.g. "850 chars", "4.8K chars", "1.2M chars").
 * @param {number} n
 * @returns {string}
 */
export function formatCompactChars(n) {
  const v = Number(n || 0);
  if (v < 1000) return `${v.toLocaleString('en-US')} chars`;
  if (v < 1000000) return `${(v / 1000).toFixed(1)}K chars`;
  return `${(v / 1000000).toFixed(2)}M chars`;
}

/**
 * Formats byte counts cleanly (e.g. 4.5 MB, 850 KB).
 * @param {number} bytes
 * @returns {string}
 */
export function formatBytes(bytes) {
  const b = Number(bytes || 0);
  if (b < 1024) return `${b} B`;
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(0)} KB`;
  if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(1)} MB`;
  return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

/**
 * Extracts 1-2 uppercase initials from a display name.
 * @param {string} name
 * @returns {string}
 */
export function initials(name) {
  const parts = String(name || '?').trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return '?';
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
}

/**
 * Formats a Unix millisecond timestamp to e.g. "10:14 AM".
 * @param {number} ms
 * @returns {string}
 */
export function formatTime(ms) {
  if (!ms) return '';
  const d = new Date(ms);
  return d.toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' });
}

/**
 * Formats YYYY-MM-DD to e.g. "Tuesday, Oct 14, 2026".
 * @param {string} isoDate
 * @returns {string}
 */
export function formatLongDate(isoDate) {
  if (!isoDate || isoDate.length < 10) return isoDate || '';
  const [y, m, d] = isoDate.split('-').map(Number);
  const dt = new Date(y, m - 1, d);
  return dt.toLocaleDateString('en-US', {
    weekday: 'long',
    month: 'short',
    day: 'numeric',
    year: 'numeric',
  });
}

/**
 * Formats YYYY-MM to e.g. "October 2026".
 * @param {string} ym
 * @returns {string}
 */
export function formatYearMonth(ym) {
  if (!ym || ym.length < 7) return ym || 'Other';
  const [y, m] = ym.split('-').map(Number);
  const dt = new Date(y, m - 1, 1);
  return dt.toLocaleDateString('en-US', { month: 'long', year: 'numeric' });
}
