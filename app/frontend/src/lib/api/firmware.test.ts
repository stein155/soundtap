// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { onPressWait, PRESS_WINDOW_MS } from '../base';
import { uploadFirmware } from './firmware';

// How long after it was sent an upload loses its connection; null: it is not lost.
let lostAfter: number | null = null;

// A stand-in XMLHttpRequest that answers at once with a report, or loses its connection.
class FakeXHR {
  public upload = { onprogress: null as unknown };
  public status = 200;
  public responseText = JSON.stringify({
    size: 1,
    modules: [],
    kernel: 'mainline',
    models: [],
    installable: true,
  });
  public timeout = 0;
  public withCredentials = false;
  public onload: (() => void) | null = null;
  public onerror: (() => void) | null = null;
  public onabort: (() => void) | null = null;
  public ontimeout: (() => void) | null = null;
  public open = vi.fn();
  public setRequestHeader = vi.fn();
  public send() {
    if (lostAfter === null) {
      queueMicrotask(() => this.onload?.());
      return;
    }
    vi.setSystemTime(Date.now() + lostAfter);
    queueMicrotask(() => this.onerror?.());
  }
}

afterEach(() => vi.unstubAllGlobals());

// ADR 0048: every install upload waits for the press on the speaker, signed or not, and the
// page says so while it waits; a check without install needs none.
describe('uploadFirmware', () => {
  const run = async (install: boolean, signature?: string) => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR);
    const before = new Set<number>();
    const fresh: boolean[] = [];
    let first = true;
    const stop = onPressWait((waits) => {
      if (first) waits.forEach((w) => before.add(w.id));
      first = false;
      fresh.push(waits.some((w) => !before.has(w.id)));
    });
    const file = new File(['stu'], 'Update.stu');
    await uploadFirmware(file, { install, onProgress: vi.fn(), signature });
    stop();
    return fresh.includes(true);
  };

  it('asks for the press for a signed package', async () => {
    expect(await run(true, 'soundtap-package v1 kind=core')).toBe(true);
  });

  it('asks for the press for an unsigned package', async () => {
    expect(await run(true)).toBe(true);
  });

  it('asks for no press for a check', async () => {
    expect(await run(false, 'soundtap-package v1 kind=core')).toBe(false);
  });
});

// The speaker answers an install nobody pressed for when its window ends, before it reads the
// file, and closes the connection, which Firefox and Safari report as a lost connection: the
// page asks the speaker how its wait ended.
describe('uploadFirmware that loses its connection', () => {
  afterEach(() => {
    lostAfter = null;
    vi.useRealTimers();
  });

  const lose = async (install: boolean, confirm?: string, after = PRESS_WINDOW_MS + 500) => {
    vi.useFakeTimers({ toFake: ['Date'] });
    lostAfter = after;
    vi.stubGlobal('XMLHttpRequest', FakeXHR);
    const fetch = vi.fn(async () => new Response(JSON.stringify({ version: '1.0.0', confirm })));
    vi.stubGlobal('fetch', fetch);
    const phases: string[] = [];
    const stop = onPressWait((waits) => waits.forEach((w) => phases.push(w.phase)));
    const file = new File(['stu'], 'Update.stu');
    const err: unknown = await uploadFirmware(file, { install, onProgress: vi.fn() }).catch(
      (e: unknown) => e
    );
    stop();
    return { err, phases, asked: fetch.mock.calls.length > 0 };
  };

  it('is the refusal when the press ran out', async () => {
    const { err, phases } = await lose(true, 'expired');
    expect(err).toMatchObject({ status: 403, code: 'not_confirmed' });
    expect(phases).toContain('expired');
  });

  it('is a failed upload when the press came', async () => {
    const { err } = await lose(true, 'confirmed');
    expect(err).toEqual(new Error('Firmware upload failed.'));
  });

  it('is a failed upload when lost before the window ended', async () => {
    const { err, asked } = await lose(true, 'expired', 1000);
    expect(err).toEqual(new Error('Firmware upload failed.'));
    expect(asked).toBe(false);
  });

  it('is a failed upload when lost long after the window', async () => {
    const { err } = await lose(true, 'expired', 5 * 60 * 1000);
    expect(err).toEqual(new Error('Firmware upload failed.'));
  });

  it('is a failed upload for a check, without asking', async () => {
    const { err, asked } = await lose(false, 'expired');
    expect(err).toEqual(new Error('Firmware upload failed.'));
    expect(asked).toBe(false);
  });
});
