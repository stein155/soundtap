// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState } from 'react';
import type { Player } from '../../lib/types';
import type { Transports } from './transport';

// How long the speaker may take to go on from the new place.
const SETTLE_MS = 8000;

// Skips within an episode: the speaker reads its file again from the new place and buffers
// for a moment, while nothing new starts. `skipping` says so, for what else shows it as
// connecting.
export function useEpisodeSkips(
  { status, station }: Player,
  send: Transports['skip']
): { skipping: boolean; skip: Transports['skip'] } {
  const episode = station?.podcast?.episode ?? '';
  const [within, setWithin] = useState('');
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const skipping = within !== '' && within === episode;
  const skip: Transports['skip'] = async (dir) => {
    // One that is still starting goes on saying so.
    if (episode !== '' && (skipping || status === 'playing' || status === 'paused')) {
      setWithin(episode);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setWithin(''), SETTLE_MS);
    }
    await send(dir);
  };
  return { skipping, skip };
}
