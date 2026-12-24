// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { later } from '../../../ui/later';

// What can be done with a recent entry loads when first asked for, not with the home page
// (loadRecentActions.native.ts: the app has it on board, and waits for nothing).
export const RecentActions = later(async () =>
  import('./RecentActions').then((m) => ({ default: m.RecentActions }))
);
