// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeAll, describe, expect, it } from 'vitest';
import { loadLanguage, makeT } from '../../../lib/i18n';
import type { RecentItem } from '../../../lib/recent';
import { serviceName } from '../../../lib/playback';
import { recentLine } from './recentLine';

const item = (source: string): RecentItem => ({
  key: `${source}:x`,
  name: 'De Ochtend',
  art: '',
  tuneInId: null,
  spotifyUri: null,
  source,
  stoppedAt: new Date().toISOString(),
  locations: ['x'],
});

describe('the service under a recent item', () => {
  beforeAll(async () => loadLanguage('ja'));

  it('keeps brand names and names a podcast in the page’s language', () => {
    const ja = makeT('ja');
    expect(serviceName(item('SPOTIFY').source, ja, '')).toBe('Spotify');
    expect(serviceName(item('PODCAST').source, ja, '')).toBe('ポッドキャスト');
    expect(recentLine(item('PODCAST'), 'ja', ja)).toMatch(/ · ポッドキャスト$/u);
  });
});
