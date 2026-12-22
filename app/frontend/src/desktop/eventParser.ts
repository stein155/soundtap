// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Allow 1 MiB of UTF-8 per line and event, well above speaker snapshots.
const MAX_EVENT = 1024 * 1024;
const encoder = new TextEncoder();

// Reads a text/event-stream as it arrives: whole lines out of the chunks, an event at each
// blank line.
export class EventParser {
  private readonly emit: (name: string, data: string) => void;
  // The unfinished last line, which never holds a line break, and its size in UTF-8.
  private buffer = '';
  private bufferBytes = 0;
  private name = 'message';
  private data: string[] = [];
  private eventSize = 0;
  // The last chunk ended in CR: an LF opening the next one belongs to the same line break.
  private afterCR = false;

  public constructor(emit: (name: string, data: string) => void) {
    this.emit = emit;
  }

  // The open line's size grows by each chunk's size, and the buffer is split only when a
  // line ends, so a large event that arrives in small chunks costs linear time. The chunks
  // come from a TextDecoderStream, which never splits a surrogate pair, so their sizes add
  // up exactly.
  public feed(chunk: string): void {
    if (chunk === '') return;
    const rest = this.afterCR && chunk.startsWith('\n') ? chunk.slice(1) : chunk;
    this.afterCR = chunk.endsWith('\r');
    this.buffer += rest;
    if (/[\r\n]/u.test(rest)) {
      const lines = this.buffer.split(/\r\n|\r|\n/u);
      this.buffer = lines.pop() ?? '';
      this.bufferBytes = encoder.encode(this.buffer).length;
      for (const line of lines) this.line(line);
    } else {
      this.bufferBytes += encoder.encode(rest).length;
    }
    if (this.eventSize + this.bufferBytes > MAX_EVENT) throw new Error('Event too large');
  }

  private line(line: string): void {
    if (line === '') {
      if (this.data.length > 0) this.emit(this.name, this.data.join('\n'));
      this.name = 'message';
      this.data = [];
      this.eventSize = 0;
    } else {
      this.eventSize += encoder.encode(line).length + 1;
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
