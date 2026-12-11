// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of reload.ts: it starts its screens again, as the web loads the page anew.
// The root (native/App.tsx) listens and mounts everything afresh; that works in a release
// build too, where DevSettings.reload does nothing.
const listeners = new Set<() => void>();

// A speaker's update leaves the app's own UI as it is: nothing to load anew (see reload.ts).
export function updateBringsUi(): boolean {
  return false;
}

export function onReload(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

export function reload(): void {
  for (const fn of listeners) fn();
}
