// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Roles react-native-web draws as their own element and React Native has no use for:
// a paragraph is a <p> on the web. roles.native.ts gives nothing.
export const paragraph = { role: 'paragraph' } as const;

// A toggle button's state: aria-pressed, which React Native does not take.
export function pressedProps(on: boolean | undefined): { 'aria-pressed'?: boolean } {
  return on === undefined ? {} : { 'aria-pressed': on };
}

// A button that opens a dialog or a menu: aria-haspopup, which React Native does not take.
export function popupProps(kind: 'dialog' | 'menu' | undefined): {
  'aria-haspopup'?: 'dialog' | 'menu';
} {
  return kind === undefined ? {} : { 'aria-haspopup': kind };
}

// A row's role as the platform names it: the web takes every ARIA role.
export const tapRole = <R extends string>(role: R): R => role;

// The current page among links or rows (aria-current).
export function currentProps(on: boolean): { 'aria-current'?: 'page' } {
  return on ? { 'aria-current': 'page' } : {};
}

// A search landmark around a search field.
export const searchRole = { role: 'search' } as const;
