// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The window around the page. The web page and the phone app have none of their own: the
// browser or the phone draws it (chrome.desktop.ts is the desktop app's).
//
// windowButtons: whose buttons share the page's top bar. On macOS the system draws them at
// the bar's left; on Windows and Linux the page draws them at its right (WindowControls).
export type WindowButtons = 'mac' | 'win' | 'linux' | null;
export const windowButtons: WindowButtons = null;

// What makes an element a handle that moves the window: nothing outside the desktop app.
export const dragRegion = {};

// Whether the page draws the window's buttons (WindowControls).
export const hasWindowControls = false;
