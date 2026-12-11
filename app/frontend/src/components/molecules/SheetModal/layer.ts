// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What a layer does to the page around it while it is open, on the web: the rest of the
// page is hidden from screen readers, Tab stays inside it, and the focus goes back to where
// it was when it closes. The notices (TopLayer) stay readable above every layer.

// Hides every other element under <body> from screen readers; returns how to undo it.
export function hideOutside(layer: HTMLElement): () => void {
  const hidden: HTMLElement[] = [];
  for (const el of Array.from(document.body.children)) {
    if (!(el instanceof HTMLElement) || el === layer || el.contains(layer)) continue;
    if (el.hasAttribute('data-top-layer') || el.getAttribute('aria-hidden') === 'true') continue;
    if (el.tagName === 'SCRIPT' || el.tagName === 'STYLE') continue;
    el.setAttribute('aria-hidden', 'true');
    hidden.push(el);
  }
  return () => {
    for (const el of hidden) el.removeAttribute('aria-hidden');
  };
}

const TABBABLE = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(',');

// What Tab reaches inside the layer, in order.
function tabbables(layer: HTMLElement): HTMLElement[] {
  return Array.from(layer.querySelectorAll<HTMLElement>(TABBABLE)).filter(
    (el) =>
      el.getAttribute('aria-disabled') !== 'true' &&
      !el.closest('[inert], [aria-hidden="true"]') &&
      (el.offsetParent !== null || el.getClientRects().length > 0 || !('getClientRects' in el))
  );
}

// Keeps Tab and Shift+Tab inside the layer: past the last control it comes round to the
// first, and back.
export function keepTab(layer: HTMLElement, e: KeyboardEvent): void {
  if (e.key !== 'Tab' || e.altKey || e.ctrlKey || e.metaKey) return;
  const all = tabbables(layer);
  const first = all.at(0);
  const last = all.at(-1);
  if (!first || !last) {
    e.preventDefault();
    return;
  }
  const at = document.activeElement;
  const inside = at instanceof Node && layer.contains(at);
  if (e.shiftKey && (at === first || !inside || at === layer)) {
    e.preventDefault();
    last.focus();
  } else if (!e.shiftKey && (at === last || !inside)) {
    e.preventDefault();
    first.focus();
  }
}
