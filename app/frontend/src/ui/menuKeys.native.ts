// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of menuKeys.ts: no keys, and the system moves a screen reader's focus.
export function menuKeyProps(_onLeave: () => void): Record<string, never> {
  return {};
}

export function focusChecked(_menu: unknown): void {
  // The screen reader starts on the menu by itself.
}

export function focusButton(_el: unknown): void {
  // The screen reader goes back to the button by itself.
}
