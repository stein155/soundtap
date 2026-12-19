// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { EventParser } from './eventParser';

function parse(chunks: string[]): [string, string][] {
  const events: [string, string][] = [];
  const parser = new EventParser((name, data) => events.push([name, data]));
  for (const chunk of chunks) parser.feed(chunk);
  return events;
}

describe('EventParser', () => {
  // Two events, the first named and with two data lines, then one unnamed.
  const want = [
    ['volume', 'a\nb'],
    ['message', 'c'],
  ];

  it.each([
    ['CRLF', '\r\n'],
    ['LF', '\n'],
    ['CR', '\r'],
  ])('reads %s line ends however the stream is split', (_label, eol) => {
    const text = `event: volume${eol}data: a${eol}data: b${eol}${eol}data: c${eol}${eol}`;
    expect(parse([text])).toEqual(want);
    for (let i = 1; i < text.length; i += 1) {
      expect(parse([text.slice(0, i), text.slice(i)])).toEqual(want);
    }
    expect(parse(Array.from(text))).toEqual(want);
  });
});
