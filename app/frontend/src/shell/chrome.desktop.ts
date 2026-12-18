// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { mark } from '../ui/mark';
// As chrome.ts says; this file stands in for it in the desktop build, so it cannot import it.
export type WindowButtons = 'mac' | 'win' | 'linux' | null;

// The desktop app draws its page up to the window's top edge (app/desktop/src-tauri): its top
// bar is the window's title bar, on macOS under the system's buttons.
function system(): WindowButtons {
  const ua = navigator.userAgent;
  if (ua.includes('Mac')) return 'mac';
  if (ua.includes('Windows')) return 'win';
  return 'linux';
}

export const windowButtons: WindowButtons = system();

// Tauri moves the window by an element with this attribute, and a double click on it
// maximizes the window.
export const dragRegion = mark('tauriDragRegion');

// Whether the page draws the window's buttons (WindowControls).
export const hasWindowControls = windowButtons === 'win' || windowButtons === 'linux';
