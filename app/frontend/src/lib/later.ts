// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// What the owner presses to save the file when the page could not: a link to tap, or the
// share sheet to open. Both need a fresh press: the wait for the speaker's button outlasts
// the one that started it, and iOS saves or shares only from a press. Apart from saveBlob.ts,
// which the app's saveBlob.native.ts replaces, so that the app's typecheck finds it too.
export type Later =
  { readonly href: string; readonly name: string } | { readonly share: () => Promise<void> };
