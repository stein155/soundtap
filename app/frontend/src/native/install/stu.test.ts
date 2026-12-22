// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const h = vi.hoisted(() => ({
  progress: [] as { totalBytesWritten: number; totalBytesExpectedToWrite: number }[],
  done: { uri: 'file:///cache/SoundTap-1.0.0.stu' } as { uri: string } | undefined,
  url: '',
}));
vi.mock('expo-file-system/legacy', () => ({
  cacheDirectory: 'file:///cache/',
  createDownloadResumable: (
    url: string,
    _dest: string,
    _options: unknown,
    onProgress: (p: (typeof h.progress)[number]) => void
  ) => {
    h.url = url;
    return {
      downloadAsync: async () => {
        h.progress.forEach(onProgress);
        return h.done;
      },
    };
  },
}));

import { fetchStu, sendStu, type Stu } from './stu';

const asset = (name: string, size = 100) => ({
  name,
  size,
  browser_download_url: `https://example.invalid/${name}`,
});
const releases = (body: unknown, status = 200) =>
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(JSON.stringify(body), { status }))
  );

beforeEach(() => {
  h.progress = [];
  h.done = { uri: 'file:///cache/SoundTap-1.0.0.stu' };
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe('fetchStu', () => {
  it('takes the newest release package, never a draft or a preview', async () => {
    releases([
      { draft: true, assets: [asset('SoundTap-1.1.0.stu')] },
      { assets: [asset('SoundTap-1.0.1-preview.stu'), asset('SoundTap-1.0.1.stu.sha256')] },
      { assets: [asset('notes.txt'), asset('SoundTap-1.0.0.stu', 40)] },
      { assets: [asset('SoundTap-0.9.0.stu')] },
    ]);
    h.progress = [
      { totalBytesWritten: 10, totalBytesExpectedToWrite: -1 },
      { totalBytesWritten: 40, totalBytesExpectedToWrite: 40 },
    ];
    const percents: number[] = [];
    const stu = await fetchStu((p) => percents.push(p));
    expect(stu).toEqual({
      uri: 'file:///cache/SoundTap-1.0.0.stu',
      name: 'SoundTap-1.0.0.stu',
      size: 40,
    });
    expect(h.url).toBe('https://example.invalid/SoundTap-1.0.0.stu');
    // Without a length from the server, the release's own size counts.
    expect(percents).toEqual([25, 100]);
  });

  it('says why when GitHub refuses', async () => {
    releases({}, 403);
    await expect(fetchStu(() => undefined)).rejects.toThrow('GitHub 403');
  });

  it('fails when no release holds a package', async () => {
    releases([{ assets: [asset('SoundTap-1.0.1-preview.stu')] }, {}]);
    await expect(fetchStu(() => undefined)).rejects.toThrow('no package in the releases');
  });

  it('fails when the download stops', async () => {
    releases([{ assets: [asset('SoundTap-1.0.0.stu')] }]);
    h.done = undefined;
    await expect(fetchStu(() => undefined)).rejects.toThrow('download stopped');
  });
});

// An XMLHttpRequest the test answers by hand.
class FakeXhr {
  static last: FakeXhr | null = null;
  status = 0;
  opened: [string, string] | null = null;
  body: FormData | null = null;
  upload = { onprogress: null as null | ((e: { loaded: number; total: number }) => void) };
  onload: null | (() => void) = null;
  onerror: null | (() => void) = null;
  constructor() {
    FakeXhr.last = this;
  }
  open(method: string, url: string) {
    this.opened = [method, url];
  }
  send(body: FormData) {
    this.body = body;
  }
}

describe('sendStu', () => {
  const stu: Stu = {
    uri: 'file:///cache/SoundTap-1.0.0.stu',
    name: 'SoundTap-1.0.0.stu',
    size: 50,
  };
  beforeEach(() => {
    vi.stubGlobal('XMLHttpRequest', FakeXhr);
    vi.stubGlobal(
      'FormData',
      class {
        fields: [string, unknown][] = [];
        append(k: string, v: unknown) {
          this.fields.push([k, v]);
        }
      }
    );
  });

  it('posts the file as the update page does, never counting past it', async () => {
    const seen: [number, number][] = [];
    const sent = sendStu('192.0.2.1', stu, (a, b) => seen.push([a, b]));
    const xhr = FakeXhr.last as FakeXhr;
    expect(xhr.opened).toEqual(['POST', 'http://192.0.2.1:17008/update.html']);
    expect(xhr.body).toMatchObject({
      fields: [['filename', { uri: stu.uri, name: stu.name, type: 'application/octet-stream' }]],
    });
    xhr.upload.onprogress?.({ loaded: 20, total: 0 });
    xhr.upload.onprogress?.({ loaded: 40, total: 60 });
    xhr.upload.onprogress?.({ loaded: 90, total: 60 });
    xhr.status = 200;
    xhr.onload?.();
    await expect(sent).resolves.toBeUndefined();
    expect(seen).toEqual([
      [20, 50],
      [40, 60],
      [60, 60],
    ]);
  });

  it('fails on an error status', async () => {
    const sent = sendStu('192.0.2.1', stu, () => undefined);
    const xhr = FakeXhr.last as FakeXhr;
    xhr.status = 500;
    xhr.onload?.();
    await expect(sent).rejects.toThrow('HTTP 500');
  });

  it('fails when the connection breaks', async () => {
    const sent = sendStu('192.0.2.1', stu, () => undefined);
    (FakeXhr.last as FakeXhr).onerror?.();
    await expect(sent).rejects.toThrow('the connection broke');
  });
});
