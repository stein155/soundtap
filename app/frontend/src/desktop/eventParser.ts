// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Allow 1 MiB of UTF-8 per line and event, well above speaker snapshots.
const MAX_EVENT = 1024 * 1024;
const encoder = new TextEncoder();

// Reads a text/event-stream as it arrives: whole lines out of the chunks, an event at each
// blank line.
export class EventParser {
  private readonly emit: (name: string, data: string) => void;
  private buffer = '';
  private name = 'message';
  private data: string[] = [];
  private eventSize = 0;
  // The last chunk ended in CR: an LF opening the next one belongs to the same line break.
  private afterCR = false;

  public constructor(emit: (name: string, data: string) => void) {
    this.emit = emit;
  }

  public feed(chunk: string): void {
    if (chunk === '') return;
    const rest = this.afterCR && chunk.startsWith('\n') ? chunk.slice(1) : chunk;
    this.afterCR = chunk.endsWith('\r');
    this.buffer += rest;
    const lines = this.buffer.split(/\r\n|\r|\n/u);
    this.buffer = lines.pop() ?? '';
    for (const line of lines) {
      const { length } = encoder.encode(line);
      if (length > MAX_EVENT) throw new Error('Event line too large');
      this.line(line, length);
    }
    if (this.eventSize + encoder.encode(this.buffer).length > MAX_EVENT)
      throw new Error('Event too large');
  }

  private line(line: string, length: number): void {
    if (line === '') {
      if (this.data.length > 0) this.emit(this.name, this.data.join('\n'));
      this.name = 'message';
      this.data = [];
      this.eventSize = 0;
    } else {
      this.eventSize += length + 1;
      if (this.eventSize > MAX_EVENT) throw new Error('Event too large');
      this.field(line);
    }
  }

  private field(line: string): void {
    if (line.startsWith('event:')) {
      this.name = line.slice('event:'.length).trim();
    } else if (line.startsWith('data:')) {
      this.data.push(line.slice('data:'.length).replace(/^ /u, ''));
    }
  }
}
