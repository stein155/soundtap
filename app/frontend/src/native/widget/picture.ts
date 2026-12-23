// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

const WAIT_MS = 5000;
// Room for a large album cover; a logo is a few kilobytes.
const MOST_BYTES = 400_000;

const asData = async (blob: Blob) =>
  new Promise<string>((done, fail) => {
    const reader = new FileReader();
    reader.onload = () => done(typeof reader.result === 'string' ? reader.result : '');
    reader.onerror = () => fail(new Error('unreadable picture'));
    reader.readAsDataURL(blob);
  });

// One picture as data; null for one that does not come, is too large, or is a drawing (SVG),
// which Android's bitmaps cannot show. picture.ios.ts is the iPhone's.
export async function loadPicture(url: string): Promise<string | null> {
  const stop = new AbortController();
  const timer = setTimeout(() => stop.abort(), WAIT_MS);
  try {
    const res = await fetch(url, { signal: stop.signal });
    const type = res.headers.get('Content-Type') ?? '';
    if (!res.ok || !/^image\/(?!svg)/u.test(type)) return null;
    const blob = await res.blob();
    return blob.size > MOST_BYTES ? null : await asData(blob);
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}
