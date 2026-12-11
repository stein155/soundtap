// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy, Suspense, type ReactNode } from 'react';

// The web page's side of Gateway.native.tsx: the speaker that served the page is the one it
// talks to, so there is none to find. Only the speaker's own setup access point opens the
// page with ?setup=wifi, and only then is its setup page loaded.
const SetupPage = lazy(async () =>
  import('../pages/SetupPage').then((m) => ({ default: m.SetupPage }))
);

const isSetup = () => new URLSearchParams(window.location.search).get('setup') === 'wifi';

export function Gateway({ children }: { readonly children: ReactNode }): ReactNode {
  return isSetup() ? (
    <Suspense fallback={null}>
      <SetupPage />
    </Suspense>
  ) : (
    children
  );
}
