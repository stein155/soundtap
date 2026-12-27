// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// An iPhone or iPad, in Safari and on the home screen alike. An iPad says it is a Mac, but a
// Mac has no touch points.
export function onIOS(nav: Pick<Navigator, 'userAgent' | 'maxTouchPoints'>): boolean {
  return (
    /iPhone|iPad|iPod/u.test(nav.userAgent) ||
    (nav.userAgent.includes('Macintosh') && nav.maxTouchPoints > 1)
  );
}

// iOS shares the file where it can: the share sheet has Save to Files among the rest. Only a
// page on https has the share sheet, not the speaker's own page on http. Every other browser,
// Android and the desktop app keep the download, also where they could share.
export function shareable(
  // canShare is missing on http and before iOS 15.
  nav: Pick<Navigator, 'userAgent' | 'maxTouchPoints'> & {
    canShare?: Navigator['canShare'] | undefined;
  },
  blob: Blob,
  name: string
): File | null {
  if (!onIOS(nav) || !nav.canShare) return null;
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

// The last file's address stays until the next one: iOS reads it after the press, and may
// read it again when the owner presses Save once more. One file in memory at most.
let kept = '';
function keep(blob: Blob): string {
  if (kept) URL.revokeObjectURL(kept);
  kept = URL.createObjectURL(blob);
  return kept;
}

// What the owner presses to save the file when the page could not: a link to tap, or the
// share sheet to open. Both need a fresh press: the wait for the speaker's button outlasts
// the one that started it, and iOS saves or shares only from a press.
export type Later =
  { readonly href: string; readonly name: string } | { readonly share: () => Promise<void> };

// saveBlob hands a downloaded file to the browser as if a link had been clicked. On iOS it
// returns what the owner presses instead (Later); null when the file has been handed over.
export async function saveBlob(blob: Blob, name: string): Promise<Later | null> {
  const file = shareable(navigator, blob, name);
  if (file) {
    try {
      await share(file);
      return null;
    } catch (e) {
      if (named(e, 'NotAllowedError')) return { share: async () => share(file) };
      throw e;
    }
  }
  const href = keep(blob);
  if (onIOS(navigator)) return { href, name };
  const a = document.createElement('a');
  a.href = href;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  return null;
}
