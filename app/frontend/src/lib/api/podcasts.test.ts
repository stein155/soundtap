// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { searchPodcasts } from './podcasts';

const answer = (body: unknown, status = 200) =>
  vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status }));

beforeEach(() => {
  vi.unstubAllGlobals();
});

describe('searchPodcasts', () => {
  it('asks in one country, without cookies, and keeps the shows with a feed', async () => {
    const fetched = answer({
      results: [
        {
          feedUrl: 'https://pod.example/feed',
          collectionName: ' De Ochtend ',
          artistName: 'NPO',
          artworkUrl600: 'https://pod.example/600.jpg',
        },
        { collectionName: 'Only at Apple' },
        { feedUrl: 'ftp://pod.example/feed', collectionName: 'No address' },
        null,
      ],
    });
    vi.stubGlobal('fetch', fetched);
    await expect(searchPodcasts('de ochtend & co', 'NL')).resolves.toEqual([
      {
        feed: 'https://pod.example/feed',
        name: 'De Ochtend',
        by: 'NPO',
        art: 'https://pod.example/600.jpg',
      },
    ]);
    expect(fetched).toHaveBeenCalledWith(
      expect.stringMatching(/country=NL&term=de%20ochtend%20%26%20co$/u),
      expect.objectContaining({ credentials: 'omit' })
    );
  });

  it('rejects when the search does not answer', async () => {
    vi.stubGlobal('fetch', answer({}, 503));
    await expect(searchPodcasts('x', 'NL')).rejects.toThrow('503');
  });
});
