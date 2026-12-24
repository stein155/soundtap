// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { TranslateFn } from '../../../lib/i18n';
import { serviceName } from '../../../lib/playback';
import { timeAgo, type RecentItem } from '../../../lib/recent';

// The quiet line under a recent entry: when it last played and on which service. A source
// the list has no name for gets none.
export function recentLine(item: RecentItem, lang: string, t: TranslateFn): string {
  return [timeAgo(item.stoppedAt, lang), serviceName(item.source, t, '')]
    .filter(Boolean)
    .join(' · ');
}
