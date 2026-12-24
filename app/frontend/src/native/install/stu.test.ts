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

import { FEED } from '../../lib/install/stock';
import { fetchStu, newestBoards, newestFeed, sendStu, type Stu } from './stu';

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
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('fetchStu', () => {
  it('takes the newest release package, never a draft or a preview', async () => {
    releases([
      { tag_name: 'v1.1.0', draft: true, assets: [asset('SoundTap-1.1.0.stu')] },
      {
        tag_name: 'v1.0.1',
        assets: [asset('SoundTap-1.0.1-preview.stu'), asset('SoundTap-1.0.1.stu.sha256')],
      },
      { tag_name: 'v1.0.0', assets: [asset('notes.txt'), asset('SoundTap-1.0.0.stu', 40)] },
      { tag_name: 'v0.9.0', assets: [asset('SoundTap-0.9.0.stu')] },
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

  it('never takes a withdrawn release', async () => {
    releases([
      {
        tag_name: 'v1.0.1',
        body: 'Withdrawn: the SoundTouch 20 loses Wi-Fi after a reboot\n\n## SoundTap 1.0.1',
        assets: [asset('SoundTap-1.0.1.stu')],
      },
      {
        tag_name: 'v1.0.0',
        body: 'Notes written on Windows\r\nWithdrawn: the line still counts',
        assets: [asset('SoundTap-1.0.0.stu')],
      },
      {
        tag_name: 'v0.9.0',
        body: '- Withdrawn: is no marker inside a list',
        assets: [asset('SoundTap-0.9.0.stu')],
      },
    ]);
    expect((await fetchStu(() => undefined)).name).toBe('SoundTap-0.9.0.stu');
  });

  it('takes the newest stable release over a newer alpha', async () => {
    releases([
      {
        tag_name: 'v1.1.0-alpha.2',
        prerelease: true,
        assets: [asset('SoundTap-1.1.0-alpha.2.stu')],
      },
      { tag_name: 'v1.0.0', assets: [asset('SoundTap-1.0.0.stu')] },
      { tag_name: 'v0.9.0', assets: [asset('SoundTap-0.9.0.stu')] },
    ]);
    expect((await fetchStu(() => undefined)).name).toBe('SoundTap-1.0.0.stu');
  });

  it('takes the newest alpha only while no stable release exists', async () => {
    releases([
      {
        tag_name: 'v0.1.0-alpha.9',
        prerelease: true,
        assets: [asset('SoundTap-0.1.0-alpha.9.stu')],
      },
      {
        tag_name: 'v0.1.0-alpha.10',
        prerelease: true,
        assets: [asset('SoundTap-0.1.0-alpha.10.stu')],
      },
      {
        tag_name: 'os-v0.1.0-alpha.3',
        prerelease: true,
        assets: [asset('SoundTap-Core-0.1.0-alpha.3.stu')],
      },
    ]);
    expect((await fetchStu(() => undefined)).name).toBe('SoundTap-0.1.0-alpha.10.stu');
  });

  it('takes an os-v release by its SoundTap-Core- package', async () => {
    releases([
      {
        tag_name: 'os-v0.1.0-alpha.22',
        prerelease: true,
        assets: [asset('SoundTap-0.1.0-alpha.22.stu'), asset('SoundTap-Core-0.1.0-alpha.22.stu')],
      },
      {
        tag_name: 'os-v0.1.0-alpha.21',
        prerelease: true,
        assets: [asset('SoundTap-Core-0.1.0-alpha.21.stu')],
      },
    ]);
    expect((await fetchStu(() => undefined)).name).toBe('SoundTap-Core-0.1.0-alpha.22.stu');
  });

  it('pages on to find a stable release behind a full page of alphas', async () => {
    const alphas = Array.from({ length: 100 }, (_, i) => ({
      tag_name: `v1.1.0-alpha.${100 - i}`,
      prerelease: true,
      assets: [asset(`SoundTap-1.1.0-alpha.${100 - i}.stu`)],
    }));
    const pages = [
      alphas,
      [{ tag_name: 'v1.0.0', assets: [asset('SoundTap-1.0.0.stu')] }, ...alphas.slice(1)],
      [{ tag_name: 'v0.9.0', assets: [asset('SoundTap-0.9.0.stu')] }],
    ];
    const urls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        urls.push(url);
        return new Response(JSON.stringify(pages[urls.length - 1] ?? []), { status: 200 });
      })
    );
    expect((await fetchStu(() => undefined)).name).toBe('SoundTap-1.0.0.stu');
    // Page 2 is full, but its stable release ends the search.
    expect(urls).toHaveLength(2);
    expect(urls[1]).toMatch(/[?&]per_page=100&page=2$/u);
  });

  it('says why when GitHub refuses', async () => {
    releases({}, 403);
    await expect(fetchStu(() => undefined)).rejects.toThrow('GitHub 403');
  });

  it('fails when no release holds a package', async () => {
    releases([{ tag_name: 'v1.0.1', assets: [asset('SoundTap-1.0.1-preview.stu')] }, {}]);
    await expect(fetchStu(() => undefined)).rejects.toThrow('no package in the releases');
  });

  it('never takes an error page for the package', async () => {
    releases([{ tag_name: 'v1.0.0', assets: [asset('SoundTap-1.0.0.stu')] }]);
    h.done = { uri: 'file:///cache/SoundTap-1.0.0.stu', status: 503 };
    await expect(fetchStu(() => undefined)).rejects.toThrow('GitHub 503');
  });

  it('fails when the download stops', async () => {
    releases([{ tag_name: 'v1.0.0', assets: [asset('SoundTap-1.0.0.stu')] }]);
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

describe('newestFeed', () => {
  const feed = (tag: string) => ({
    name: 'soundtouch',
    size: 1,
    browser_download_url: `https://example.invalid/${tag}/soundtouch`,
  });

  it('takes the feed of the newest stable release', async () => {
    releases([
      {
        tag_name: 'v1.1.0-alpha.2',
        prerelease: true,
        assets: [asset('SoundTap-1.1.0-alpha.2.stu'), feed('v1.1.0-alpha.2')],
      },
      { tag_name: 'v1.0.0', assets: [asset('SoundTap-1.0.0.stu'), feed('v1.0.0')] },
      { tag_name: 'v0.9.0', assets: [asset('SoundTap-0.9.0.stu'), feed('v0.9.0')] },
    ]);
    expect(await newestFeed()).toBe('https://example.invalid/v1.0.0/soundtouch');
  });

  it('keeps the feed on main for a release without one', async () => {
    releases([{ tag_name: 'v1.0.0', assets: [asset('SoundTap-1.0.0.stu')] }]);
    expect(await newestFeed()).toBe(FEED);
  });

  it('keeps the feed on main when GitHub does not answer', async () => {
    vi.useFakeTimers();
    const hang = async (_url: string, init?: RequestInit): Promise<Response> =>
      new Promise((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () => reject(new Error('aborted')));
      });
    vi.stubGlobal('fetch', vi.fn(hang));
    const lookup = newestFeed();
    await vi.advanceTimersByTimeAsync(15_000);
    expect(await lookup).toBe(FEED);
  });

  it('keeps the feed on main when GitHub refuses', async () => {
    releases({}, 403);
    expect(await newestFeed()).toBe(FEED);
  });
});

// Which speakers a release is for, from its own feed: an untested model is only installed with a
// release that names it.
describe('newestBoards', () => {
  const feed = 'https://example.invalid/soundtouch';
  const web = (feedAnswer: () => Response) =>
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) =>
        url === feed
          ? feedAnswer()
          : new Response(
              JSON.stringify([
                {
                  tag_name: 'v1.0.0',
                  assets: [asset('SoundTap-1.0.0.stu'), asset('SoundTap-1.0.0-preview.stu')].concat(
                    asset('soundtouch')
                  ),
                },
              ])
            )
      )
    );

  it('reads them from the feed of the newest release', async () => {
    web(() => new Response('<DEVICE ID="0x0920"/><DEVICE ID="0x093C"/>'));
    expect(await newestBoards()).toEqual(['0x0920', '0x093C']);
  });

  it('come with the ordinary package, for the setup network without internet', async () => {
    web(() => new Response('<DEVICE ID="0x0924"/>'));
    expect(await fetchStu(() => undefined)).toMatchObject({
      name: 'SoundTap-1.0.0.stu',
      boards: ['0x0924'],
    });
  });

  it('are not known when the feed cannot be read', async () => {
    web(() => new Response('', { status: 503 }));
    expect((await fetchStu(() => undefined)).boards).toBeUndefined();
    await expect(newestBoards()).rejects.toThrow('GitHub 503');
  });
});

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
