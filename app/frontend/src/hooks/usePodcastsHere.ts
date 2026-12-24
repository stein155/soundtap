// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import { getPodcasts } from '../lib/api/podcasts';

// Whether the speaker has podcasts at all: one with an older SoundTap refuses an alarm or a
// scene that plays one.
export function usePodcastsHere(speaker: string): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => {
    let live = true;
    void getPodcasts(speaker).then(
      () => live && setReady(true),
      () => live && setReady(false)
    );
    return () => {
      live = false;
    };
  }, [speaker]);
  return ready;
}
