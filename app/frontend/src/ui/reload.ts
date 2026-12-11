// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Starts the app again: on the web the page loads anew. reload.native.ts is the app's.
export function reload(): void {
  window.location.reload();
}

// The page loads anew instead: nothing to mount again.
export function onReload(_fn: () => void): () => void {
  return () => undefined;
}
