// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// iOS saves no file from a download link, in Safari and on the home screen alike: there the
// file goes to the share sheet (Save to Files among the rest). An iPad says it is a Mac, but
// a Mac has no touch points. Every other browser, Android and the desktop app keep the
// download, also where they could share.
export function shareable(
  // canShare is missing before iOS 15.
  nav: Pick<Navigator, 'userAgent' | 'maxTouchPoints'> & {
    canShare?: Navigator['canShare'] | undefined;
  },
  blob: Blob,
  name: string
): File | null {
  const ios =
    /iPhone|iPad|iPod/u.test(nav.userAgent) ||
    (nav.userAgent.includes('Macintosh') && nav.maxTouchPoints > 1);
  if (!ios || !nav.canShare) return null;
  const file = new File([blob], name, { type: blob.type || 'application/zip' });
  return nav.canShare({ files: [file] }) ? file : null;
}

const named = (e: unknown, name: string): boolean =>
  typeof e === 'object' && e !== null && (e as { name?: unknown }).name === name;

// Closing the share sheet is the owner's choice, not a failure.
async function share(file: File): Promise<void> {
  try {
    await navigator.share({ files: [file] });
  } catch (e) {
    if (!named(e, 'AbortError')) throw e;
  }
}

// saveBlob hands a downloaded file to the browser as if a link had been clicked. The share
// sheet only opens from a press; after the wait for the speaker's button that press has
// expired, so saveBlob then returns what a fresh press (an Opslaan button) calls. null: done.
export async function saveBlob(blob: Blob, name: string): Promise<(() => Promise<void>) | null> {
  const file = shareable(navigator, blob, name);
  if (file) {
    try {
      await share(file);
      return null;
    } catch (e) {
      if (named(e, 'NotAllowedError')) return async () => share(file);
      throw e;
    }
  }
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
  return null;
}
