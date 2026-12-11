// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Shared by the web's drawing and the app's (index.native.tsx).
export type ModelKey = 'st10' | 'st20' | 'st300' | 'wla';

// Which drawing a speaker gets, from the model it reports: the speaker's own type
// ("SoundTouch Wireless Link Adapter") or its short name ("WLA", "ST300"). Unknown models
// get the ST10's.
export function modelKey(model = ''): ModelKey {
  if (/Wireless Link|^WLA$/iu.test(model)) return 'wla';
  if (model.includes('300')) return 'st300';
  if (model.includes('20')) return 'st20';
  return 'st10';
}
