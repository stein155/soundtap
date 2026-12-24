// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import { spotifyStatus, statusView } from '../lib/spotify';

// Whether the speaker can play from Spotify itself: only then an alarm or a scene on it can.
export function useSpotifyReady(speaker: string): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => {
    let live = true;
    void spotifyStatus(speaker).then(
      (status) => live && setReady(['ready', 'connecting'].includes(statusView(status))),
      () => live && setReady(false)
    );
    return () => {
      live = false;
    };
  }, [speaker]);
  return ready;
}
