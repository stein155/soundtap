// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy } from 'react';

// Copying the presets loads when first opened, not with the home page
// (loadCopySheet.native.ts: the app has it on board, and waits for nothing).
export const CopySheet = lazy(async () =>
  import('./CopySheet').then((m) => ({ default: m.CopySheet }))
);
