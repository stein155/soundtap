// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createDownloadResumable, cacheDirectory } from 'expo-file-system/legacy';
import { FEED, feedBoards, uploadURL } from '../../lib/install/stock';

// The package of the newest release, SoundTap-<version>.stu (not a preview), from GitHub, chosen
// as install.sh and a speaker's peer install choose (RELEASING.md): never a draft or a withdrawn
// release, the newest stable release, and an alpha only while no stable release exists.
const RELEASES =
  process.env['EXPO_PUBLIC_SOUNDTAP_RELEASES'] ??
  'https://api.github.com/repos/stein155/soundtap/releases';
// GitHub lists newest first, so the first page with a stable release has the newest one.
const PER_PAGE = 100;
const PAGES = 5;
// GitHub's answer for one page, as install.sh's curl -m 15: past it the wizard would wait on.
const PAGE_MS = 15_000;

export interface Stu {
  uri: string;
  name: string;
  size: number;
  // The speakers this release is for, by their ids in its feed; not known without one.
  boards?: readonly string[] | undefined;
}

interface Release {
  tag_name?: string;
  body?: string | null;
  draft?: boolean;
  prerelease?: boolean;
  assets?: { name: string; size: number; browser_download_url: string }[];
}

interface Candidate {
  name: string;
  url: string;
  size: number;
  // The release's update feed (the asset "soundtouch"), when it has one.
  feed: string | undefined;
  key: number[];
  alpha: boolean;
}

// A release's package and its version as a sort key, or null when it is no candidate. A line of
// the notes that starts with "Withdrawn:" withdraws a release (RELEASING.md).
function candidate(rel: Release): Candidate | null {
  if (rel.draft === true || /^Withdrawn:/mu.test(rel.body ?? '')) return null;
  const v = /^(?<os>os-)?v(?<version>(?<x>\d+)\.(?<y>\d+)\.(?<z>\d+)(?:-alpha\.(?<n>\d+))?)$/u.exec(
    rel.tag_name ?? ''
  )?.groups;
  if (!v) return null;
  // Up to 0.1.0-alpha.22 a release was os-v<version> with SoundTap-Core-<version>.stu.
  const name = `SoundTap-${v['os'] === undefined ? '' : 'Core-'}${v['version'] ?? ''}.stu`;
  // A release without its package is passed over, where a speaker's peer install fails on it;
  // every published release carries one.
  const a = rel.assets?.find((x) => x.name === name);
  if (!a) return null;
  const feed = rel.assets?.find((x) => x.name === 'soundtouch')?.browser_download_url;
  const alpha = v['n'] !== undefined || rel.prerelease === true;
  // An alpha sorts before the release of its number.
  const key = [
    Number(v['x']),
    Number(v['y']),
    Number(v['z']),
    v['n'] === undefined ? Infinity : Number(v['n']),
  ];
  return { name, url: a.browser_download_url, size: a.size, feed, key, alpha };
}

const newer = (a: number[], b: number[]): boolean => {
  const i = a.findIndex((n, j) => n !== b[j]);
  return i >= 0 && (a[i] ?? 0) > (b[i] ?? 0);
};

async function gitHub<T>(url: string, accept: string, read: (r: Response) => Promise<T>) {
  const c = new AbortController();
  const timer = setTimeout(() => c.abort(), PAGE_MS);
  try {
    const r = await fetch(url, { headers: { Accept: accept }, signal: c.signal });
    if (!r.ok) throw new Error(`GitHub ${r.status}`);
    return await read(r);
  } finally {
    clearTimeout(timer);
  }
}

const releasePage = async (query: string): Promise<Release[]> =>
  gitHub(
    `${RELEASES}${RELEASES.includes('?') ? '&' : '?'}${query}`,
    'application/vnd.github+json',
    // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- GitHub's REST API fixes this shape, and every field read is optional or tested
    async (r) => (await r.json()) as Release[]
  );

const boardsIn = async (feed: string): Promise<string[]> =>
  gitHub(feed, '*/*', async (r) => feedBoards(await r.text()));

async function newestPackage(): Promise<Candidate> {
  const best: { stable?: Candidate; alpha?: Candidate } = {};
  for (let page = 1; page <= PAGES && best.stable === undefined; page++) {
    const query = `per_page=${PER_PAGE}&page=${page}`;
    // eslint-disable-next-line no-await-in-loop -- one page after another, until a stable release
    const releases = await releasePage(query);
    for (const rel of releases) {
      const c = candidate(rel);
      if (c === null) continue;
      const kind = c.alpha ? 'alpha' : 'stable';
      const kept = best[kind];
      if (kept === undefined || newer(c.key, kept.key)) best[kind] = c;
    }
    if (releases.length < PER_PAGE) break;
  }
  const pick = best.stable ?? best.alpha;
  if (pick) return pick;
  throw new Error('no package in the releases');
}

// The feed Bose's software on a speaker downloads the newest release from: that release's own
// feed. The file on main names an old release and stays only for when the release has no feed or
// GitHub does not answer, as install.sh's release_feeds does.
export async function newestFeed(): Promise<string> {
  try {
    return (await newestPackage()).feed ?? FEED;
  } catch {
    return FEED;
  }
}

// The speakers the newest release is for, by their ids in its feed. Throws when GitHub does not
// answer: not knowing is no reason to say that a speaker is not among them.
export const newestBoards = async (): Promise<readonly string[]> =>
  boardsIn((await newestPackage()).feed ?? FEED);

export async function fetchStu(onPercent: (p: number) => void): Promise<Stu> {
  const pkg = await newestPackage();
  const dest = `${cacheDirectory ?? ''}${pkg.name}`;
  const task = createDownloadResumable(pkg.url, dest, {}, (p) => {
    const total = p.totalBytesExpectedToWrite > 0 ? p.totalBytesExpectedToWrite : pkg.size;
    onPercent(total > 0 ? Math.round((p.totalBytesWritten / total) * 100) : 0);
  });
  const done = await task.downloadAsync();
  if (!done) throw new Error('download stopped');
  // An error page is saved as the file too, and must not go to the speaker.
  if (done.status !== 200) throw new Error(`GitHub ${done.status}`);
  // Now, as the setup network the phone goes to next has no internet.
  const boards =
    pkg.feed === undefined ? undefined : await boardsIn(pkg.feed).catch(() => undefined);
  return { uri: done.uri, name: pkg.name, size: pkg.size, boards };
}

// Sends the package as the update page's form does (field "filename"), reporting the bytes
// sent as they go. Bose's updater answers once it has the whole file.
export async function sendStu(
  host: string,
  stu: Stu,
  onProgress: (sent: number, total: number) => void
): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', uploadURL(host));
    // A development build's network inspector reads the body twice, so the bytes counted can
    // run past the file: never more than all of it.
    xhr.upload.onprogress = (e) => {
      const total = e.total > 0 ? Math.max(e.total, stu.size) : stu.size;
      onProgress(Math.min(e.loaded, total), total);
    };
    xhr.onload = () =>
      xhr.status >= 200 && xhr.status < 300 ? resolve() : reject(new Error(`HTTP ${xhr.status}`));
    xhr.onerror = () => reject(new Error('the connection broke'));
    const form = new FormData();
    // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- React Native's FormData sends a file named by its uri; the DOM typing knows only Blob
    form.append('filename', {
      uri: stu.uri,
      name: stu.name,
      type: 'application/octet-stream',
    } as unknown as Blob);
    xhr.send(form);
  });
}
