// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Limits the speaker enforces, mirrored so the UI stops input where the speaker would
// refuse it.

// A SoundTouch has six preset keys, and the API addresses them as slots 1..6.
export const PRESET_COUNT = 6;

// settings.NormalizeName accepts at most 63 bytes (one DNS-SD label). maxLength counts
// UTF-16 units, so the field also cuts what is typed with fitName.
export const NAME_MAX_LENGTH = 63;

const utf8 = new TextEncoder();

// The start of a name that fits the speaker's 63 bytes of UTF-8, in whole characters: a
// letter with an accent, Cyrillic or Greek takes two, Chinese, Japanese or Korean three.
export function fitName(name: string): string {
  let bytes = 0;
  let out = '';
  for (const ch of name) {
    bytes += utf8.encode(ch).length;
    if (bytes > NAME_MAX_LENGTH) break;
    out += ch;
  }
  return out;
}
