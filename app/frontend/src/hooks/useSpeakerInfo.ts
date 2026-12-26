// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState } from 'react';
import { spotifyStatus, statusView } from '../lib/spotify';
import { versionLabel } from '../lib/version';
import { refused } from '../lib/failure';
import { useSpeakerResource } from './speaker/resource';
import { ensureResource, refreshResource } from './speaker/store';
import { usePageVisible } from './usePageVisible';
import type { Settings } from '../lib/types';

// How long after a failed read of Spotify's status it is asked again: twice as long after each
// failure in a row, up to a minute, so a speaker away for days is not asked every few seconds.
const RETRY_MS = 5000;
const MAX_RETRY_MS = 60000;

export interface SpeakerInfo {
  settings: Settings | null;
  version: string;
  // Whether Spotify is linked; null until the speaker has said.
  spotifyReady: boolean | null;
  reload: () => void;
}

// Slow-changing facts about the selected speaker: its settings, the soundtapd version. They
// are the page's one copy (speaker/store.ts), kept per speaker: after a room switch the
// previous room's facts (its group-volume policy above all) must not stand in for the new
// one's while it loads, and a save on the settings page shows here without a reload.
export function useSpeakerInfo(speaker: string): SpeakerInfo {
  const settings = useSpeakerResource('settings', speaker);
  const version = useSpeakerResource('version', speaker);
  const [spotifyReady, setSpotifyReady] = useState<boolean | null>(null);
  const [generation, setGeneration] = useState(0);
  const failures = useRef({ speaker, count: 0 });

  useEffect(() => {
    void ensureResource('settings', speaker);
    void ensureResource('version', speaker);
  }, [speaker]);

  // Back on screen: Spotify's status again, picked or let go in the Spotify app meanwhile,
  // instead of what the page read when it first opened.
  const visible = usePageVisible();
  const wasHidden = useRef(false);
  useEffect(() => {
    if (!visible) {
      wasHidden.current = true;
      return;
    }
    if (!wasHidden.current) return;
    wasHidden.current = false;
    setGeneration((g) => g + 1);
  }, [visible]);

  useEffect(() => {
    let live = true;
    let retry: ReturnType<typeof setTimeout> | undefined;
    // Ready, not spotifyLinked: the card offers to browse, which a session coming up cannot yet.
    spotifyStatus()
      .then((s) => {
        if (!live) return;
        failures.current = { speaker, count: 0 };
        setSpotifyReady(statusView(s) === 'ready');
      })
      .catch((e: unknown) => {
        if (!live) return;
        if (refused(e)) {
          failures.current = { speaker, count: 0 };
          setSpotifyReady(false);
          return;
        }
        // Not known, rather than not linked: the card asked to link a Spotify that was, and
        // went on asking once the speaker was back.
        setSpotifyReady(null);
        // Counted per speaker: another room's misses say nothing about this one.
        const count = failures.current.speaker === speaker ? failures.current.count : 0;
        failures.current = { speaker, count: count + 1 };
        const wait = Math.min(RETRY_MS * 2 ** count, MAX_RETRY_MS);
        retry = setTimeout(() => setGeneration((g) => g + 1), wait);
      });
    return () => {
      live = false;
      clearTimeout(retry);
    };
  }, [speaker, generation]);

  return {
    settings: settings ?? null,
    version: versionLabel(version),
    spotifyReady,
    reload: () => {
      void refreshResource('settings', speaker);
      void refreshResource('version', speaker);
      setGeneration((g) => g + 1);
    },
  };
}
