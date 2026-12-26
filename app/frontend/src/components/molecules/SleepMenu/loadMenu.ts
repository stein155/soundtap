// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { later } from '../../../ui/later';
import type { SleepChoices as Choices } from './Menu';

// The menu of lengths loads when the sleep timer is first opened, not with the first page
// (loadMenu.native.ts: the app has it on board). It stays once opened, so a script that does
// not come closes it with a toast, and the next tap fetches it again (ui/later.tsx).
export const SleepChoices = later<ComponentProps<typeof Choices>>(
  async () => import('./Menu').then((m) => ({ default: m.SleepChoices })),
  { open: (p) => p.at !== null, close: (p) => p.onClose() }
);
