// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of themeColor.ts: a phone's status bar has no colour of its own, only light or
// dark signs. A layer that sets a colour (now playing) is dark, whatever the scheme, so its
// signs are light while it shows (shell/SystemBars.native.tsx).
export const THEME_COLOR = { light: '#f9f9f9', dark: '#121212' };

let layer: string | null = null;
const listeners = new Set<() => void>();

function set(next: string | null): void {
  if (next === layer) return;
  layer = next;
  listeners.forEach((fn) => fn());
}

export function applyThemeColor(): void {
  // the scheme's own signs are SystemBars's
}

export const setThemeColor = (color: string): void => set(color);
export const resetThemeColor = (): void => set(null);

export const hasLayerColor = (): boolean => layer !== null;

export function onLayerColor(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

export function washColor(wash: string): string {
  const [r = 0, g = 0, b = 0] = wash.split(' ').map((n) => Math.round(Number(n) * 0.55));
  const hex = (n: number) => Math.max(0, Math.min(255, n)).toString(16).padStart(2, '0');
  return `#${hex(r)}${hex(g)}${hex(b)}`;
}
