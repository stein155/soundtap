// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { timeAgo, type RecentItem } from '../../../lib/recent';

const SERVICE: Record<string, string> = {
  TUNEIN: 'TuneIn',
  SPOTIFY: 'Spotify',
  PODCAST: 'Podcast',
};

// The quiet line under a recent entry: when it last played and on which service.
export function recentLine(item: RecentItem, lang: string): string {
  return [timeAgo(item.stoppedAt, lang), SERVICE[item.source]].filter(Boolean).join(' · ');
}

export const serviceName = (item: RecentItem): string => SERVICE[item.source] ?? '';
