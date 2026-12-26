// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy } from 'react';

// The menu of lengths loads when the sleep timer is first opened, not with the first page
// (loadMenu.native.ts: the app has it on board).
export const SleepChoices = lazy(async () =>
  import('./Menu').then((m) => ({ default: m.SleepChoices }))
);
