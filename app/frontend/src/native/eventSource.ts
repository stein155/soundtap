// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import RNEventSource from 'react-native-sse';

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

  private readonly es: RNEventSource<string>;
  private state = NativeEventSource.CONNECTING;

  public constructor(url: string) {
    this.es = new RNEventSource<string>(url, { pollingInterval: 0 });
    this.es.addEventListener('open', () => {
      this.state = NativeEventSource.OPEN;
      this.onopen?.();
    });
    const failed = () => {
      if (this.state === NativeEventSource.CLOSED) return;
      this.state = NativeEventSource.CLOSED;
      this.onerror?.();
    };
    this.es.addEventListener('error', failed);
    this.es.addEventListener('close', failed);
  }

  public get readyState(): number {
    return this.state;
  }

  public addEventListener(name: string, fn: (e: { data: string | null }) => void): void {
    this.es.addEventListener(name, (e) => {
      fn({ data: 'data' in e ? e.data : null });
    });
  }

  public close(): void {
    this.state = NativeEventSource.CLOSED;
    this.es.removeAllEventListeners();
    this.es.close();
  }
}

// lib/events.ts reaches for the global, as in a browser.
export function installEventSource(): void {
  Object.assign(globalThis, { EventSource: NativeEventSource });
}
