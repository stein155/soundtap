// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { onPressWait } from '../base';
import { getInstallFailures, uploadFirmware } from './firmware';

// A stand-in XMLHttpRequest that answers at once with a report.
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
    queueMicrotask(() => this.onload?.());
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

describe('getInstallFailures', () => {
  it('reads the count of failed installs, and null from a speaker that does not keep it', async () => {
    const answer = (body: unknown) => async () => Response.json(body);
    vi.stubGlobal('fetch', vi.fn(answer({ counters: { installFailures: 2 } })));
    expect(await getInstallFailures()).toBe(2);
    vi.stubGlobal('fetch', vi.fn(answer({ counters: {} })));
    expect(await getInstallFailures()).toBeNull();
  });
});
