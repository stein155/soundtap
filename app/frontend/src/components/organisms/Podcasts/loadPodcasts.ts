// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { later } from '../../../ui/later';
import type { PodcastPreset as Preset } from './PodcastPreset';

// The podcasts load when first opened, not with the home page (loadPodcasts.native.ts: the
// app has them on board, and waits for nothing).
export const Podcasts = later(async () => import('.').then((m) => ({ default: m.Podcasts })));
// A show on its way to a preset stays once asked for: a script that does not come closes it
// with a toast (ui/later.tsx).
export const PodcastPreset = later<ComponentProps<typeof Preset>>(
  async () => import('./PodcastPreset').then((m) => ({ default: m.PodcastPreset })),
  { open: (p) => p.preset !== null, close: (p) => p.onClose() }
);
