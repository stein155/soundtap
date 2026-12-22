// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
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
    expect(() => parse([`${line}aa\n`])).toThrow('Event too large');
  });

  it('rejects an oversized multibyte line before and after its newline', () => {
    const line = `data: ${'界'.repeat(349524)}`;
    expect(() => parse([line])).toThrow('Event too large');
    expect(() => parse([`${line}\n`])).toThrow('Event too large');
  });

  it('counts a line split into many chunks up to the exact byte limit', () => {
    const parser = new EventParser(() => undefined);
    const piece = '界'.repeat(1024);
    parser.feed('data: ');
    for (let i = 0; i < 341; i += 1) parser.feed(piece);
    parser.feed('a'.repeat(1024 * 1024 - 6 - 341 * 3 * 1024));
    expect(() => parser.feed('a')).toThrow('Event too large');
  });

  it('encodes a line fed one character at a time in linear time', () => {
    const encode = vi.spyOn(TextEncoder.prototype, 'encode');
    const text = `data: ${'a'.repeat(8192)}\n\n`;
    expect(parse(Array.from(text))).toEqual([['message', 'a'.repeat(8192)]]);
    const encoded = encode.mock.calls.reduce((n, [s]) => n + (s?.length ?? 0), 0);
    encode.mockRestore();
    expect(encoded).toBeLessThan(3 * text.length);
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
