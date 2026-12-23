// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createDownloadResumable, cacheDirectory } from 'expo-file-system/legacy';
import { uploadURL } from '../../lib/install/stock';

// The newest release's package, SoundTap-<version>.stu (not a preview), from GitHub.
const RELEASES =
  process.env['EXPO_PUBLIC_SOUNDTAP_RELEASES'] ??
  'https://api.github.com/repos/stein155/soundtap/releases?per_page=30';

export interface Stu {
  uri: string;
  name: string;
  size: number;
}

interface Release {
  draft?: boolean;
  assets?: { name: string; size: number; browser_download_url: string }[];
}

async function newestPackage(): Promise<{ name: string; url: string; size: number }> {
  const r = await fetch(RELEASES, { headers: { Accept: 'application/vnd.github+json' } });
  if (!r.ok) throw new Error(`GitHub ${r.status}`);
  // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- GitHub's REST API fixes this shape, and every field read is optional or tested
  const releases = (await r.json()) as Release[];
  for (const rel of releases) {
    if (rel.draft === true) continue;
    const a = rel.assets?.find(
      (x) => /^SoundTap-[\w.-]+\.stu$/u.test(x.name) && !x.name.includes('preview')
    );
    if (a) return { name: a.name, url: a.browser_download_url, size: a.size };
  }
  throw new Error('no package in the releases');
}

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
  return { uri: done.uri, name: pkg.name, size: pkg.size };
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
