// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppTarget } from './appTarget';

// The app's install wizard reaches a speaker in setup mode over the speaker's own network.
// A web page cannot: there it is left out, and the page points to the app instead.
export function AppInstall(_: { readonly target: AppTarget; readonly onClose: () => void }): null {
  return null;
}
