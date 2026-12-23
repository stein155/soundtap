// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A colour made darker, so white text reads on it.
export function darker(colour: string, part: number): string {
  const parts = [1, 3, 5].map((at) => Math.round(parseInt(colour.slice(at, at + 2), 16) * part));
  return `#${parts.map((v) => v.toString(16).padStart(2, '0')).join('')}`;
}
