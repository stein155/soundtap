// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { statusOf } from './failure';
import type { I18nKey } from './i18n';

// How a podcast is kept wherever the page keeps something to play (a preset, an alarm, a
// recent): the source PODCAST, and as its location what starts of the show and its feed,
// "new:https://…". The rest about podcasts loads with their page (lib/podcasts.ts).
export const PODCAST = 'PODCAST';

export const feedOf = (location: string): string => location.slice(location.indexOf(':') + 1);

// Why an episode did not start where that is not the speaker's doing: its own server is
// away, or no longer has it. null for the rest.
export function startFailure(err: unknown): I18nKey | null {
  const fields: { code?: unknown } = typeof err === 'object' && err !== null ? err : {};
  if (fields.code === 'feed_failed') return 'podFailAway';
  return statusOf(err) === 404 ? 'podFailGone' : null;
}

// The same from the speaker's few words, once the episode was asked for (internal/player
// failReason, internal/podcasts).
export function failKey(reason: string): I18nKey {
  if (reason.startsWith('DNS') || reason === 'cannot connect') return 'podFailAway';
  if (reason.startsWith('TLS')) return 'failTLS';
  return reason === 'no stream address' ? 'podFailGone' : 'podFailOther';
}

// A show as the page passes it around.
export interface ShowRef {
  feed: string;
  name: string;
  art: string;
}
