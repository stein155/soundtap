// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import RNEventSource from 'react-native-sse';

// How long one connection is kept. react-native-sse keeps the whole stream read so far (its
// XMLHttpRequest's responseText) until the connection ends: a stream open for days, pinged
// every 5 s, kept growing. After this a fresh connection takes over, unseen by lib/events.ts.
const ROLL_MS = 30 * 60 * 1000;

type Listener = (e: { data: string | null }) => void;

// The browser's EventSource, as much of it as lib/events.ts uses, over react-native-sse:
// React Native has none of its own. The stream never reconnects by itself here; a stream
// that fails or ends reads as CLOSED, and lib/events.ts opens a fresh one, as it does on the
// web for a refused stream.
export class NativeEventSource {
  public static readonly CONNECTING = 0;
  public static readonly OPEN = 1;
  public static readonly CLOSED = 2;

  public onopen: (() => void) | null = null;
  public onerror: (() => void) | null = null;

  private es: RNEventSource<string>;
  private next: RNEventSource<string> | null = null;
  private roll: ReturnType<typeof setTimeout> | undefined;
  private state = NativeEventSource.CONNECTING;
  private readonly listeners: [string, Listener][] = [];
  private readonly url: string;

  public constructor(url: string) {
    this.url = url;
    this.es = this.connect();
    this.es.addEventListener('open', () => {
      this.state = NativeEventSource.OPEN;
      this.rollLater();
      this.onopen?.();
    });
  }

  public get readyState(): number {
    return this.state;
  }

  public addEventListener(name: string, fn: Listener): void {
    this.listeners.push([name, fn]);
    this.listen(this.es, name, fn);
  }

  public close(): void {
    this.state = NativeEventSource.CLOSED;
    clearTimeout(this.roll);
    for (const es of [this.es, this.next]) {
      es?.removeAllEventListeners();
      es?.close();
    }
    this.next = null;
  }

  // A connection whose failure, once it is the one in use, closes this stream.
  private connect(): RNEventSource<string> {
    const es = new RNEventSource<string>(this.url, { pollingInterval: 0 });
    const failed = () => {
      if (this.state === NativeEventSource.CLOSED || es !== this.es) return;
      this.close();
      this.onerror?.();
    };
    es.addEventListener('error', failed);
    es.addEventListener('close', failed);
    return es;
  }

  private listen(es: RNEventSource<string>, name: string, fn: Listener): void {
    es.addEventListener(name, (e) => {
      if (es === this.es) fn({ data: 'data' in e ? e.data : null });
    });
  }

  // A fresh connection, which takes over once it is open; the old one is let go then. One
  // that fails to open is dropped and the old one carries on, to be tried again later.
  private rollLater(): void {
    clearTimeout(this.roll);
    this.roll = setTimeout(() => {
      const next = this.connect();
      this.next = next;
      for (const [name, fn] of this.listeners) this.listen(next, name, fn);
      next.addEventListener('open', () => {
        if (this.next !== next) return;
        const old = this.es;
        this.es = next;
        this.next = null;
        old.removeAllEventListeners();
        old.close();
        this.rollLater();
      });
      const dropped = () => {
        if (this.next !== next) return;
        this.next = null;
        next.removeAllEventListeners();
        next.close();
        this.rollLater();
      };
      next.addEventListener('error', dropped);
      next.addEventListener('close', dropped);
    }, ROLL_MS);
  }
}

// lib/events.ts reaches for the global, as in a browser.
export function installEventSource(): void {
  Object.assign(globalThis, { EventSource: NativeEventSource });
}
