// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy } from 'react';

// The search and the whole recent list load when first opened, not with the home page
// (loadSourcePage.native.ts: the app has them on board, and waits for nothing).
export const SourcePage = lazy(async () =>
  import('./SourcePage').then((m) => ({ default: m.SourcePage }))
);
