// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { TranslateFn } from '../../../lib/i18n';
import { timeAgo, type RecentItem } from '../../../lib/recent';

// Brand names, not translated; a podcast is named in the page's language.
const SERVICE: Record<string, string> = {
  TUNEIN: 'TuneIn',
  SPOTIFY: 'Spotify',
};

export const serviceName = (item: RecentItem, t: TranslateFn): string =>
  item.source === 'PODCAST' ? t('podSource') : (SERVICE[item.source] ?? '');

// The quiet line under a recent entry: when it last played and on which service.
export function recentLine(item: RecentItem, lang: string, t: TranslateFn): string {
  return [timeAgo(item.stoppedAt, lang), serviceName(item, t)].filter(Boolean).join(' · ');
}
