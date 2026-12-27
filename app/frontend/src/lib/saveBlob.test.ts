// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { onIOS, saveBlob, shareable } from './saveBlob';

const iPhone = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15';
const mac = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15';
const android = 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 Chrome/131.0';
const zip = new Blob(['zip'], { type: 'application/zip' });
const nav = (userAgent: string, maxTouchPoints = 0, canShare: boolean | null = true) => ({
  userAgent,
  maxTouchPoints,
  // null: a browser without canShare, as every one on http.
  canShare: canShare === null ? undefined : () => canShare,
});

describe('onIOS', () => {
  it('knows an iPhone, and an iPad that says it is a Mac', () => {
    expect(onIOS(nav(iPhone, 5))).toBe(true);
    expect(onIOS(nav(mac, 5))).toBe(true);
  });

  it('leaves a Mac, the desktop app and Android alone', () => {
    expect(onIOS(nav(mac))).toBe(false);
    expect(onIOS(nav(android, 5))).toBe(false);
  });
});

describe('shareable', () => {
  it('shares on iOS where the page has the share sheet', () => {
    const file = shareable(nav(iPhone, 5), zip, 'soundtap-support.zip');
    expect(file?.name).toBe('soundtap-support.zip');
    expect(file?.type).toBe('application/zip');
    expect(shareable(nav(mac, 5), zip, 'a.zip')).not.toBeNull();
  });

  it('downloads on a Mac and on Android, also where they could share', () => {
    expect(shareable(nav(mac), zip, 'a.zip')).toBeNull();
    expect(shareable(nav(android, 5), zip, 'a.zip')).toBeNull();
  });

  it('does not share on iOS without the share sheet or where it refuses the file', () => {
    expect(shareable(nav(iPhone, 5, null), zip, 'a.zip')).toBeNull();
    expect(shareable(nav(iPhone, 5, false), zip, 'a.zip')).toBeNull();
  });
});

describe('saveBlob', () => {
  let made: string[];
  let revoked: string[];
  let clicked: { href: string; download: string }[];
  beforeEach(() => {
    made = [];
    revoked = [];
    clicked = [];
    // jsdom has no object URLs; a subclass keeps the rest of URL as it is.
    vi.stubGlobal(
      'URL',
      class extends URL {
        public static override createObjectURL = (): string => {
          made.push(`blob:${made.length}`);
          return made.at(-1) ?? '';
        };
        public static override revokeObjectURL = (url: string): void => {
          revoked.push(url);
        };
      }
    );
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function click(
      this: HTMLAnchorElement
    ) {
      clicked.push({ href: this.href, download: this.download });
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  const on = (userAgent: string, touch: number, share?: (data: ShareData) => Promise<void>) => {
    const spy = vi.fn(share);
    vi.stubGlobal('navigator', {
      ...nav(userAgent, touch, share ? true : null),
      ...(share ? { share: spy } : {}),
    });
    return spy;
  };

  it('downloads elsewhere, and keeps the file until the next one', async () => {
    on(android, 5);
    expect(await saveBlob(zip, 'a.zip')).toBeNull();
    expect(clicked).toEqual([{ href: 'blob:0', download: 'a.zip' }]);
    expect(revoked).not.toContain('blob:0');
    await saveBlob(zip, 'b.zip');
    expect(revoked).toEqual(['blob:0']);
  });

  it('hands iOS on http a link for the owner to tap', async () => {
    on(iPhone, 5);
    expect(await saveBlob(zip, 'a.zip')).toEqual({ href: 'blob:0', name: 'a.zip' });
    expect(clicked).toEqual([]);
    // Only the file before it, from the test before, goes.
    expect(revoked).not.toContain('blob:0');
  });

  it('opens the share sheet with the file', async () => {
    const share = on(iPhone, 5, async () => Promise.resolve());
    expect(await saveBlob(zip, 'a.zip')).toBeNull();
    expect(share).toHaveBeenCalledWith({ files: [expect.any(File)] });
    expect(made).toEqual([]);
  });

  it('takes a closed share sheet as done', async () => {
    on(iPhone, 5, async () => Promise.reject(new DOMException('closed', 'AbortError')));
    expect(await saveBlob(zip, 'a.zip')).toBeNull();
  });

  it('hands back the share for a fresh press once the first has expired', async () => {
    const share = on(iPhone, 5, async () =>
      Promise.reject(new DOMException('no gesture', 'NotAllowedError'))
    );
    const later = await saveBlob(zip, 'a.zip');
    expect(later && 'share' in later).toBe(true);
    share.mockResolvedValue();
    if (later && 'share' in later) await later.share();
    expect(share).toHaveBeenCalledTimes(2);
  });

  it('fails on any other refusal of the share sheet', async () => {
    on(iPhone, 5, async () => Promise.reject(new TypeError('bad file')));
    await expect(saveBlob(zip, 'a.zip')).rejects.toThrow('bad file');
  });
});
