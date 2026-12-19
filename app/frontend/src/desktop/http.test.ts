// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const native = vi.hoisted(() => vi.fn());
vi.mock('@tauri-apps/plugin-http', () => ({ fetch: native }));

const page = vi.fn();
let http: typeof import('./http');

beforeEach(async () => {
  vi.resetModules();
  native.mockReset();
  page.mockReset();
  vi.stubGlobal('fetch', page);
  http = await import('./http');
});

afterEach(() => vi.unstubAllGlobals());

describe('desktop HTTP', () => {
  it('uses the page for relative and same-origin requests', async () => {
    page.mockResolvedValue(new Response());
    await http.desktopFetch('/asset.js');
    await http.desktopFetch(`${window.location.origin}/asset.js`);
    expect(page).toHaveBeenCalledTimes(2);
    expect(native).not.toHaveBeenCalled();
  });

  it('sends speaker requests natively without losing headers', async () => {
    native.mockImplementation(async (_url: string, init: RequestInit) => {
      const headers = new Headers(init.headers);
      expect(headers.get('Accept')).toBe('application/json');
      expect(headers.get('X-Request-ID')).toBe('one');
      expect(headers.get('Origin')).toBe('');
      return new Response();
    });
    await http.desktopFetch('http://192.168.1.2/api/version', {
      headers: { Accept: 'application/json', 'X-Request-ID': 'one' },
    });
    expect(native).toHaveBeenCalledOnce();
  });

  it('aborts a streaming request when closed', async () => {
    let signal: AbortSignal | undefined;
    native.mockImplementation(async (_url: string, init: RequestInit) => {
      signal = init.signal ?? undefined;
      return new Promise((_resolve, reject) => {
        signal?.addEventListener('abort', () => reject(new Error('aborted')));
      });
    });
    const source = new http.DesktopEventSource('http://192.168.1.2/api/events');
    const onerror = vi.fn();
    source.onerror = onerror;
    source.close();
    await new Promise((resolve) => {
      setTimeout(resolve, 0);
    });
    expect(signal?.aborted).toBe(true);
    expect(source.readyState).toBe(http.DesktopEventSource.CLOSED);
    expect(onerror).not.toHaveBeenCalled();
  });
});
