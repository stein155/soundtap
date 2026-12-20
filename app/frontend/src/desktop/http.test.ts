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

  it.each([
    'http://soundtap.local/api/version',
    'http://192.168.1.20:8080/api/version',
    'http://10.1.2.3:8090/info',
    'http://172.31.0.2/api/events',
    'http://169.254.1.2/api/version',
    'http://kitchen.local/api/version',
    'http://kitchen.local:8080/api/version',
    'http://192.0.2.1:17008/update.html',
    'http://[fd00::5]/api/version',
    'http://[fe80::5]:8080/api/version',
  ])('routes local speaker address %s through native HTTP', async (url) => {
    native.mockResolvedValue(new Response());
    await http.desktopFetch(url);
    expect(native).toHaveBeenCalledOnce();
  });

  it.each([
    'http://example.com/',
    'http://10.evil.example/',
    'http://kitchen.lan/',
    'http://evil.local.example.com/',
    'http://172.32.0.1/',
    'http://127.0.0.1/',
    'http://100.64.0.1/',
    'http://[2001:db8::1]/',
    'https://github.com/stein155/soundtap/releases',
  ])('keeps external request %s on the page path', async (url) => {
    page.mockResolvedValue(new Response());
    await http.desktopFetch(url);
    expect(page).toHaveBeenCalledOnce();
    expect(native).not.toHaveBeenCalled();
  });

  it.each([
    ['manual address', 'http://192.168.1.20:8080'],
    ['discovered address', 'http://10.1.2.3'],
  ])('probes a %s through native HTTP', async (_label, origin) => {
    native.mockResolvedValue(new Response('{"api":1}'));
    vi.stubGlobal('fetch', http.desktopFetch);
    const { answers } = await import('../shell/gatewayParts');
    expect(await answers(origin)).toBe(true);
    expect(native).toHaveBeenCalledOnce();
  });

  it('reaches the stock setup address and asks it to download the feed', async () => {
    native.mockResolvedValueOnce(
      new Response('<info deviceID="123"><name>Kitchen</name><type>ST20</type></info>')
    );
    native.mockResolvedValueOnce(new Response('<ok/>'));
    vi.stubGlobal('fetch', http.desktopFetch);
    const { stockInfo, startInstall, FEED } = await import('../lib/install/stock');
    expect(await stockInfo('192.0.2.1')).toMatchObject({ deviceID: '123', name: 'Kitchen' });
    expect(await startInstall('192.0.2.1')).toBe(true);
    expect(native).toHaveBeenCalledWith(
      'http://192.0.2.1:8090/swUpdateStart',
      expect.objectContaining({ method: 'POST', body: `<swUpdateStart indexUrl="${FEED}"/>` })
    );
  });

  it('retains the headers of a Request sent to a speaker', async () => {
    native.mockImplementation(async (_input: Request, init: RequestInit) => {
      expect(new Headers(init.headers).get('Authorization')).toBe('Bearer example');
      return new Response();
    });
    await http.desktopFetch(
      new Request('http://192.168.1.20/api/version', {
        headers: { Authorization: 'Bearer example' },
      })
    );
    expect(native).toHaveBeenCalledOnce();
  });

  it('keeps firmware and stock requests on the speaker path', async () => {
    native.mockResolvedValue(new Response());
    const init = {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ confirm: true }),
    };
    await http.desktopFetch('http://192.168.1.20/api/core-update', init);
    await http.desktopFetch('http://192.168.1.20/api/stock/device', init);
    expect(native).toHaveBeenCalledTimes(2);
    expect(native).toHaveBeenCalledWith(
      'http://192.168.1.20/api/core-update',
      expect.objectContaining({ method: 'POST', body: init.body })
    );
    expect(native).toHaveBeenCalledWith(
      'http://192.168.1.20/api/stock/device',
      expect.objectContaining({ method: 'POST', body: init.body })
    );
  });

  it('does not reopen a fulfilled stream after close', async () => {
    native.mockResolvedValue(new Response('event: update\ndata: hello\n\n'));
    const source = new http.DesktopEventSource('http://192.168.1.2/api/events');
    const onopen = vi.fn();
    const onerror = vi.fn();
    const ondata = vi.fn();
    source.onopen = onopen;
    source.onerror = onerror;
    source.addEventListener('update', ondata);
    source.close();
    expect(source.readyState).toBe(http.DesktopEventSource.CLOSED);
    await new Promise((resolve) => {
      setTimeout(resolve, 0);
    });
    expect(source.readyState).toBe(http.DesktopEventSource.CLOSED);
    expect(onopen).not.toHaveBeenCalled();
    expect(onerror).not.toHaveBeenCalled();
    expect(ondata).not.toHaveBeenCalled();
  });

  it('stops delivering events and listeners when a listener closes the source', async () => {
    native.mockResolvedValue(
      new Response('event: state\ndata: first\n\nevent: state\ndata: second\n\n')
    );
    const source = new http.DesktopEventSource('http://192.168.1.2/api/events');
    const first = vi.fn(() => source.close());
    const second = vi.fn();
    source.addEventListener('state', first);
    source.addEventListener('state', second);
    await new Promise((resolve) => {
      setTimeout(resolve, 0);
    });
    expect(first).toHaveBeenCalledOnce();
    expect(first).toHaveBeenCalledWith({ data: 'first' });
    expect(second).not.toHaveBeenCalled();
    expect(source.readyState).toBe(http.DesktopEventSource.CLOSED);
  });

  it.each([
    ['a stalled line', [`data: ${'x'.repeat(600000)}`, 'x'.repeat(500000)]],
    ['a multi-line event', [`data: ${'x'.repeat(600000)}\n`, `data: ${'y'.repeat(500000)}\n`]],
  ])('closes on %s and accepts events on a new connection', async (_label, chunks) => {
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        for (const chunk of chunks) controller.enqueue(new TextEncoder().encode(chunk));
      },
    });
    native
      .mockResolvedValueOnce(new Response(stream))
      .mockResolvedValueOnce(new Response('event: state\ndata: recovered\n\n'));
    const source = new http.DesktopEventSource('http://192.168.1.2/api/events');
    const data = vi.fn();
    source.addEventListener('state', data);
    await new Promise<void>((resolve) => {
      source.onerror = resolve;
    });
    expect(source.readyState).toBe(http.DesktopEventSource.CLOSED);
    expect(data).not.toHaveBeenCalled();

    const next = new http.DesktopEventSource('http://192.168.1.2/api/events');
    next.addEventListener('state', data);
    await new Promise<void>((resolve) => {
      next.onerror = resolve;
    });
    expect(data).toHaveBeenCalledWith({ data: 'recovered' });
    expect(native).toHaveBeenCalledTimes(2);
  });

  it('reopens the watched stream after an oversized event', async () => {
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(new TextEncoder().encode(`data: ${'x'.repeat(1048577)}`));
      },
    });
    page
      .mockResolvedValueOnce(new Response(stream))
      .mockResolvedValueOnce(new Response('event: state\ndata: {"volume":12}\n\n'));
    vi.stubGlobal('EventSource', http.DesktopEventSource);
    const { subscribeState } = await import('../lib/events');
    const onerror = vi.fn();
    let close: () => void = vi.fn();
    const state = await new Promise<unknown>((resolve) => {
      close = subscribeState({ onError: onerror, onState: resolve });
    });
    close();
    expect(onerror).toHaveBeenCalled();
    expect(state).toMatchObject({ volume: 12 });
    expect(page).toHaveBeenCalledTimes(2);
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
