// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Limits the speaker enforces, mirrored so the UI stops input where the speaker would
// refuse it.

// A SoundTouch has six preset keys, and the API addresses them as slots 1..6.
export const PRESET_COUNT = 6;

// settings.NormalizeName accepts at most 63 bytes (one DNS-SD label). maxLength counts
// UTF-16 units, so a name goes to the speaker through fitName.
export const NAME_MAX_LENGTH = 63;

const utf8 = new TextEncoder();

// The start of a name that fits the speaker's 63 bytes of UTF-8: a letter with an accent,
// Cyrillic or Greek takes two, Chinese, Japanese or Korean three. Cut between code points:
// a letter whose accent or variation selector does not fit goes with it, and a joiner left
// at the end goes too.
const joins = (ch: string) => /\p{M}/u.test(ch) || ['\u200d', '\ufe0e', '\ufe0f'].includes(ch);
export function fitName(name: string): string {
  const out: string[] = [];
  let bytes = 0;
  for (const ch of name) {
    bytes += utf8.encode(ch).length;
    if (bytes > NAME_MAX_LENGTH) {
      if (joins(ch)) {
        while (out.length > 0 && joins(out[out.length - 1] ?? '')) out.pop();
        out.pop();
      }
      while (out[out.length - 1] === '\u200d') out.pop();
      return out.join('').trim();
    }
    out.push(ch);
  }
  return name;
}
