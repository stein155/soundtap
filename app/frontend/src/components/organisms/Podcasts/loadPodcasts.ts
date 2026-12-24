// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { later } from '../../../ui/later';

// The podcasts load when first opened, not with the home page (loadPodcasts.native.ts: the
// app has them on board, and waits for nothing).
export const Podcasts = later(async () => import('.').then((m) => ({ default: m.Podcasts })));
export const PodcastPreset = later(async () =>
  import('./PodcastPreset').then((m) => ({ default: m.PodcastPreset }))
);
