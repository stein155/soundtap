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

  it('accepts a multibyte event at the byte limit', () => {
    const payload = '界'.repeat(349523);
    expect(parse([`data: ${payload}\n\n`])).toEqual([['message', payload]]);
  });

  it('enforces exact byte boundaries for completed lines and events', () => {
    const line = `data: ${'a'.repeat(1024 * 1024 - 7)}`;
    expect(parse([`${line}\n\n`])[0]?.[1]).toHaveLength(1024 * 1024 - 7);
    expect(() => parse([`${line}a\n`])).toThrow('Event too large');
    expect(() => parse([`${line}aa\n`])).toThrow('Event line too large');
  });

  it('rejects an oversized multibyte line before and after its newline', () => {
    const line = `data: ${'界'.repeat(349524)}`;
    expect(() => parse([line])).toThrow('Event too large');
    expect(() => parse([`${line}\n`])).toThrow('Event line too large');
  });

  it('counts multibyte data across lines and partial chunks', () => {
    const first = `data: ${'界'.repeat(200000)}\n`;
    const second = `data: ${'界'.repeat(150000)}`;
    expect(() => parse([first, second])).toThrow('Event too large');
    expect(() => parse([first, `${second}\n`])).toThrow('Event too large');
  });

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
