// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of roles.ts.
export const paragraph = {};

// The app tells a toggle's state by its label (show / hide).
export function pressedProps(_on: boolean | undefined): Record<string, never> {
  return {};
}

// The app says what a button opens in its label.
export function popupProps(_kind: 'dialog' | 'menu' | undefined): Record<string, never> {
  return {};
}

// React Native has no menuitemradio: a menu's choice is a menuitem, its state in its label.
export function tapRole(
  role: 'button' | 'switch' | 'radio' | 'checkbox' | 'menuitemradio'
): 'button' | 'switch' | 'radio' | 'checkbox' | 'menuitem' {
  return role === 'menuitemradio' ? 'menuitem' : role;
}

// The app's screen reader is told where it is by the screen's title.
export function currentProps(_on: boolean): Record<string, never> {
  return {};
}

export const searchRole = {};
