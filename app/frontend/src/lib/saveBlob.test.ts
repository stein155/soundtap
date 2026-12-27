// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { saveBlob, shareable } from './saveBlob';

const iPhone = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15';
const mac = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15';
const android = 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 Chrome/131.0';
const zip = new Blob(['zip'], { type: 'application/zip' });
const nav = (userAgent: string, maxTouchPoints = 0, canShare: boolean | null = true) => ({
  userAgent,
  maxTouchPoints,
  // null: a browser without canShare.
  canShare: canShare === null ? undefined : () => canShare,
});

describe('shareable', () => {
  it('shares on an iPhone, in Safari and on the home screen alike', () => {
    const file = shareable(nav(iPhone, 5), zip, 'soundtap-support.zip');
    expect(file?.name).toBe('soundtap-support.zip');
    expect(file?.type).toBe('application/zip');
  });

  it('shares on an iPad, which says it is a Mac', () => {
    expect(shareable(nav(mac, 5), zip, 'a.zip')).not.toBeNull();
  });

  it('downloads on a Mac, on Android and on the desktop, also where they could share', () => {
    expect(shareable(nav(mac), zip, 'a.zip')).toBeNull();
    expect(shareable(nav(android, 5), zip, 'a.zip')).toBeNull();
  });

  it('downloads on an iOS that cannot share the file', () => {
    expect(shareable(nav(iPhone, 5, false), zip, 'a.zip')).toBeNull();
    expect(shareable(nav(iPhone, 5, null), zip, 'a.zip')).toBeNull();
  });
});

describe('saveBlob on an iPhone', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const onIPhone = (share: (data: ShareData) => Promise<void>) => {
    const spy = vi.fn(share);
    vi.stubGlobal('navigator', { ...nav(iPhone, 5), share: spy });
    return spy;
  };

  it('opens the share sheet with the file', async () => {
    const share = onIPhone(async () => Promise.resolve());
    expect(await saveBlob(zip, 'a.zip')).toBeNull();
    expect(share).toHaveBeenCalledWith({ files: [expect.any(File)] });
  });

  it('takes a closed share sheet as done', async () => {
    onIPhone(async () => Promise.reject(new DOMException('closed', 'AbortError')));
    expect(await saveBlob(zip, 'a.zip')).toBeNull();
  });

  it('hands back the share for a fresh press once the first has expired', async () => {
    const share = onIPhone(async () =>
      Promise.reject(new DOMException('no gesture', 'NotAllowedError'))
    );
    const later = await saveBlob(zip, 'a.zip');
    expect(later).toBeTypeOf('function');
    share.mockResolvedValue();
    await later?.();
    expect(share).toHaveBeenCalledTimes(2);
  });
});
