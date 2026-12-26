// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The desktop app's side of reload.ts: its UI is its own bundle, as the phone app's is, so a
// speaker's update brings it nothing new to load. Starting again still loads the page anew.

export function updateBringsUi(): boolean {
  return false;
}

export function reload(): void {
  window.location.reload();
}

// The page loads anew instead: nothing to mount again.
export function onReload(_fn: () => void): () => void {
  return () => undefined;
}
