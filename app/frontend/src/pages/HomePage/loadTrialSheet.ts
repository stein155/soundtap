// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy } from 'react';

// Only a speaker on trial asks its question, so it loads with the first one that does, not with
// the home page (loadTrialSheet.native.ts: the app has it on board).
export const TrialSheet = lazy(async () =>
  import('../../components/organisms/TrialSheet').then((m) => ({ default: m.TrialSheet }))
);
