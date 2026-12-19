// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { fetch as nativeFetch } from '@tauri-apps/plugin-http';
import { EventParser } from './eventParser';

// The desktop app's requests to a speaker go out from Rust, not from the web view. A web
// view request carries the app's own origin (tauri://localhost, http://tauri.localhost),
// and soundtapd refuses a write from another origin (internal/web/guard.go); Bose's ports
// 8090 and 17008 send no CORS headers at all. The phone app sends no Origin either.
const pageFetch = globalThis.fetch.bind(globalThis);

function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input;
  return input instanceof URL ? input.href : input.url;
}

function isLocalIP(hostname: string): boolean {
  const parts = hostname.split('.').map(Number);
  if (parts.length !== 4 || parts.some((part) => !Number.isInteger(part) || part < 0 || part > 255))
    return false;
  return isLocalRange(parts);
}

function isLocalRange(parts: number[]): boolean {
  const [a, b, c, d] = parts;
  return (
    a === 10 ||
    (a === 172 && b !== undefined && b >= 16 && b <= 31) ||
    (a === 192 && b === 168) ||
    (a === 169 && b === 254) ||
    (a === 192 && b === 0 && c === 2 && d === 1)
  );
}

// Speakers use IPv4 on the local network or an mDNS name: soundtap.local or the speaker's own
// <name>.local.
function isSpeaker(url: string): boolean {
  if (!/^http:\/\//iu.test(url)) return false;
  const parsed = new URL(url);
  if (parsed.origin === window.location.origin || parsed.username || parsed.password) return false;
  return (
    parsed.hostname.endsWith('.local') ||
    /^\[(?:f[cd]|fe[89ab])[0-9a-f:]+\]$/u.test(parsed.hostname) ||
    isLocalIP(parsed.hostname)
  );
}

export async function desktopFetch(
  input: RequestInfo | URL,
  init?: RequestInit
): Promise<Response> {
  if (!isSpeaker(urlOf(input))) return pageFetch(input, init);
  // An empty Origin is left out altogether (the plugin's unsafe-headers feature): soundtapd
  // then takes the request as the phone app's, which sends none.
  const headers = new Headers(
    init?.headers ?? (input instanceof Request ? input.headers : undefined)
  );
  headers.set('Origin', '');
  return nativeFetch(input, { ...init, headers });
}

// The browser's EventSource, as much of it as lib/events.ts uses (native/eventSource.ts
// is the phone's), read from a streamed response. It never reconnects by itself: a stream
// that fails or ends reads as CLOSED, and lib/events.ts opens a fresh one.
export class DesktopEventSource {
  public static readonly CONNECTING = 0;
  public static readonly OPEN = 1;
  public static readonly CLOSED = 2;

  public onopen: (() => void) | null = null;
  public onerror: (() => void) | null = null;

  private state = DesktopEventSource.CONNECTING;
  private readonly abort = new AbortController();
  private readonly listeners = new Map<string, ((e: { data: string }) => void)[]>();

  public constructor(url: string) {
    void this.run(url);
  }

  public get readyState(): number {
    return this.state;
  }

  public addEventListener(name: string, fn: (e: { data: string }) => void): void {
    this.listeners.set(name, [...(this.listeners.get(name) ?? []), fn]);
  }

  public close(): void {
    this.state = DesktopEventSource.CLOSED;
    this.abort.abort();
  }

  private fail(): void {
    if (this.state === DesktopEventSource.CLOSED) return;
    this.state = DesktopEventSource.CLOSED;
    this.onerror?.();
  }

  private dispatch(name: string, data: string): void {
    for (const fn of this.listeners.get(name) ?? []) fn({ data });
  }

  private async run(url: string): Promise<void> {
    try {
      const r = await desktopFetch(url, {
        headers: { Accept: 'text/event-stream' },
        signal: this.abort.signal,
      });
      if (!r.ok || !r.body) {
        this.fail();
        return;
      }
      this.state = DesktopEventSource.OPEN;
      this.onopen?.();
      const reader = r.body.pipeThrough(new TextDecoderStream()).getReader();
      const parser = new EventParser((name, data) => {
        this.dispatch(name, data);
      });
      for (;;) {
        // eslint-disable-next-line no-await-in-loop -- a stream is read one chunk at a time
        const { done, value } = await reader.read();
        if (done) break;
        parser.feed(value);
      }
    } catch {
      // Closed by us, or the connection broke: either way the stream is over.
    }
    this.fail();
  }
}
