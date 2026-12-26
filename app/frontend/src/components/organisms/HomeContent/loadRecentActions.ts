// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { later } from '../../../ui/later';
import type { RecentActions as Actions } from './RecentActions';

// What can be done with a recent entry loads when first asked for, not with the home page
// (loadRecentActions.native.ts: the app has it on board, and waits for nothing). It stays
// once asked for, so a script that does not come closes it with a toast (ui/later.tsx).
export const RecentActions = later<ComponentProps<typeof Actions>>(
  async () => import('./RecentActions').then((m) => ({ default: m.RecentActions })),
  { open: (p) => p.item !== null, close: (p) => p.onClose() }
);
