// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The status bar's colour in the app is native/App.tsx's (expo-status-bar): a layer cannot
// tint it as it tints a browser's bar (themeColor.ts).
export const THEME_COLOR = { light: '#f9f9f9', dark: '#121212' };

export function applyThemeColor(): void {
  // nothing to tint
}

export function setThemeColor(_color: string): void {
  // nothing to tint
}

export function resetThemeColor(): void {
  // nothing to tint
}

export function washColor(wash: string): string {
  const [r = 0, g = 0, b = 0] = wash.split(' ').map((n) => Math.round(Number(n) * 0.55));
  const hex = (n: number) => Math.max(0, Math.min(255, n)).toString(16).padStart(2, '0');
  return `#${hex(r)}${hex(g)}${hex(b)}`;
}
