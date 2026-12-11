// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of loadSourcePage.ts: the page is in the app's bundle, so it is there at once.
// A lazy one would suspend for a frame and flash the loading page at every page change.
export { SourcePage } from './SourcePage';
