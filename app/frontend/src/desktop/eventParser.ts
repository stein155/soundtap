// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Reads a text/event-stream as it arrives: whole lines out of the chunks, an event at each
// blank line.
export class EventParser {
  private readonly emit: (name: string, data: string) => void;
  private buffer = '';
  private name = 'message';
  private data: string[] = [];

  public constructor(emit: (name: string, data: string) => void) {
    this.emit = emit;
  }

  public feed(chunk: string): void {
    this.buffer += chunk;
    const lines = this.buffer.split(/\r\n|\r|\n/u);
    this.buffer = lines.pop() ?? '';
    for (const line of lines) this.line(line);
  }

  private line(line: string): void {
    if (line === '') {
      if (this.data.length > 0) this.emit(this.name, this.data.join('\n'));
      this.name = 'message';
      this.data = [];
    } else if (line.startsWith('event:')) {
      this.name = line.slice('event:'.length).trim();
    } else if (line.startsWith('data:')) {
      this.data.push(line.slice('data:'.length).replace(/^ /u, ''));
    }
  }
}
