// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

/* eslint-disable max-classes-per-file -- XMLHttpRequest and FormData stand-ins */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

interface Progress {
  totalBytesWritten: number;
  totalBytesExpectedToWrite: number;
}
const h = vi.hoisted(
  (): { progress: Progress[]; done: { uri: string; status: number } | undefined; url: string } => ({
    progress: [],
    done: { uri: 'file:///cache/SoundTap-1.0.0.stu', status: 200 },
    url: '',
  })
);
vi.mock('expo-file-system/legacy', () => ({
  cacheDirectory: 'file:///cache/',
  createDownloadResumable: (
    url: string,
    _dest: string,
    _options: unknown,
    onProgress: (p: Progress) => void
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
  h.done = { uri: 'file:///cache/SoundTap-1.0.0.stu', status: 200 };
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

  it('never takes an error page for the package', async () => {
    releases([{ assets: [asset('SoundTap-1.0.0.stu')] }]);
    h.done = { uri: 'file:///cache/SoundTap-1.0.0.stu', status: 503 };
    await expect(fetchStu(() => undefined)).rejects.toThrow('GitHub 503');
  });

  it('fails when the download stops', async () => {
    releases([{ assets: [asset('SoundTap-1.0.0.stu')] }]);
    h.done = undefined;
    await expect(fetchStu(() => undefined)).rejects.toThrow('download stopped');
  });
});

// An XMLHttpRequest the test answers by hand.
class FakeXhr {
  public static last: FakeXhr | null = null;
  public status = 0;
  public opened: [string, string] | null = null;
  public body: FormData | null = null;
  public upload: { onprogress: null | ((e: { loaded: number; total: number }) => void) } = {
    onprogress: null,
  };
  public onload: null | (() => void) = null;
  public onerror: null | (() => void) = null;
  public constructor() {
    FakeXhr.last = this;
  }
  public open(method: string, url: string): void {
    this.opened = [method, url];
  }
  public send(body: FormData): void {
    this.body = body;
  }
}
const lastXhr = (): FakeXhr => {
  if (FakeXhr.last === null) throw new Error('no request');
  return FakeXhr.last;
};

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
        public fields: [string, unknown][] = [];
        public append(k: string, v: unknown): void {
          this.fields.push([k, v]);
        }
      }
    );
  });

  it('posts the file as the update page does, never counting past it', async () => {
    const seen: [number, number][] = [];
    const sent = sendStu('192.0.2.1', stu, (a, b) => seen.push([a, b]));
    const xhr = lastXhr();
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
    const xhr = lastXhr();
    xhr.status = 500;
    xhr.onload?.();
    await expect(sent).rejects.toThrow('HTTP 500');
  });

  it('fails when the connection breaks', async () => {
    const sent = sendStu('192.0.2.1', stu, () => undefined);
    lastXhr().onerror?.();
    await expect(sent).rejects.toThrow('the connection broke');
  });
});
