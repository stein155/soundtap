// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  useState,
  useEffect,
  useCallback,
  useRef,
  type Dispatch,
  type RefObject,
  type SetStateAction,
} from 'react';
import type { NowPlaying, PlayTarget } from '../../lib/types';
import {
  PENDING_MAX_MS,
  pendingOutcome,
  stopHold,
  type Pending,
  type Picked,
} from '../../lib/speakerPlayer';

// What is on screen, by name: the station or list, and its song.
interface Shown {
  name: string;
  track: string;
}

export interface OptimisticPlay {
  nowPlaying: NowPlaying | null;
  pending: Pending | null;
  gaveUp: Pending | null;
  lastPicked: Picked | null;
  shownRef: RefObject<Shown>;
  applyNowPlaying: (np: NowPlaying | null | undefined) => void;
  playOptimistic: (station: PlayTarget | null) => Pending | null;
  stopOptimistic: () => void;
  cancelPending: (which?: Pending | null) => void;
  reset: () => void;
  releaseStopHold: () => void;
  flipPlayStatus: (playStatus: string) => () => void;
}

// The target a tap sets, with what it switches away from.
const pendingFor = (station: PlayTarget, shown: Shown): Pending => ({
  name: station.name || '',
  tuneInId: station.tuneInId || null,
  logo: station.logo || '',
  since: Date.now(),
  prevName: shown.name,
  track: station.track,
  artist: station.artist,
  prevTrack: shown.track,
  podcast: station.podcast,
  source: station.source,
});

// How long a pause or resume shown at once holds against readings that still say the
// state before: Spotify answers once it has paused (up to 3 s), a key on a podcast or a
// phone on Bluetooth before the player has.
export const FLIP_HOLD_MS = 5000;

interface Flip {
  from: string;
  to: string;
  source: string;
  name: string;
  until: number;
}

// Whether a reading is of what was playing when the flip was made.
const sameItem = (np: NowPlaying, f: Flip): boolean =>
  !np.standby && (np.source ?? '') === f.source && (np.stationName ?? '') === f.name;

// A pause or resume shows at once, before the speaker says it has done it. Until a reading
// says the new state, or FLIP_HOLD_MS passes, a reading of the same item with the state
// before shows the new one (`held`), so a read already on its way cannot flip it back. The
// function flipPlayStatus returns puts the state before back, for a request that failed,
// unless the speaker has said the new state meanwhile.
function useFlip(
  nowPlaying: NowPlaying | null,
  setNowPlaying: Dispatch<SetStateAction<NowPlaying | null>>
): { flipPlayStatus: OptimisticPlay['flipPlayStatus']; held: (np: NowPlaying) => NowPlaying } {
  // Read by a tap, between renders.
  const nowRef = useRef(nowPlaying);
  useEffect(() => {
    nowRef.current = nowPlaying;
  }, [nowPlaying]);
  const flipRef = useRef<Flip | null>(null);
  const held = useCallback((np: NowPlaying): NowPlaying => {
    const f = flipRef.current;
    if (!f) return np;
    if (sameItem(np, f) && np.playStatus === f.from && Date.now() < f.until)
      return { ...np, playStatus: f.to };
    flipRef.current = null;
    return np;
  }, []);
  const flipPlayStatus = useCallback(
    (to: string) => {
      const was = nowRef.current;
      if (!was || was.standby) return () => undefined;
      const f: Flip = {
        from: was.playStatus ?? '',
        to,
        source: was.source ?? '',
        name: was.stationName ?? '',
        until: Date.now() + FLIP_HOLD_MS,
      };
      flipRef.current = f;
      const shown = { ...was, playStatus: to };
      nowRef.current = shown;
      setNowPlaying(shown);
      return () => {
        if (flipRef.current !== f) return;
        flipRef.current = null;
        setNowPlaying((p) =>
          p && sameItem(p, f) && p.playStatus === to ? { ...p, playStatus: f.from } : p
        );
      };
    },
    [setNowPlaying]
  );
  return { flipPlayStatus, held };
}

// The playback side of useSpeaker: the raw now-playing, and the optimistic target a tap
// holds on screen until the box actually plays it (see useSpeaker for why).
export function useOptimisticPlay(): OptimisticPlay {
  const [nowPlaying, setNowPlaying] = useState<NowPlaying | null>(null); // raw normalised speaker state
  const [pending, setPending] = useState<Pending | null>(null); // target after a tap
  const [gaveUp, setGaveUp] = useState<Pending | null>(null); // a target the box could not play
  // Identity (logo + TuneIn id) of the station we last picked. The speaker's
  // own now-playing reports tuneInId: null and often a blank art right after a
  // switch, so once pending clears we'd otherwise drop back to the initials
  // fallback until TuneIn enrichment warms up. We keep what we already knew and
  // backfill it for the same station so the logo never regresses.
  const [lastPicked, setLastPicked] = useState<Picked | null>(null);
  const { flipPlayStatus, held } = useFlip(nowPlaying, setNowPlaying);

  // Read by applyNowPlaying, which runs from timers and the SSE stream.
  const pendingRef = useRef<Pending | null>(null);
  useEffect(() => {
    pendingRef.current = pending;
  }, [pending]);
  // The hard cap also holds when no state read arrives at all: applyNowPlaying only
  // checks it on a successful read.
  useEffect(() => {
    if (!pending) return undefined;
    const timer = setTimeout(
      () => setPending((p) => (p === pending ? null : p)),
      Math.max(0, pending.since + PENDING_MAX_MS - Date.now())
    );
    return () => clearTimeout(timer);
  }, [pending]);
  // What is on screen now (real or pending), so a tap can remember which station
  // it switches away from.
  const shownRef = useRef<Shown>({ name: '', track: '' });
  // Set on Stop: while it holds, ignore the box still reporting the old station
  // as playing (its state transitions lag, just like on start).
  const stopHoldRef = useRef(0);

  // Fold a fresh now-playing (from a poll or an SSE push) into local state: object /
  // {standby} / null-or-undefined when unknown. Both sources funnel through here so the
  // optimistic holds behave identically whichever delivered the update.
  const applyNowPlaying = useCallback(
    (np: NowPlaying | null | undefined) => {
      // Right after Stop the box still reports the old station as PLAY_STATE for a
      // moment; ignore now-playing until it catches up or the hold expires, so the
      // stopped station doesn't pop back on screen.
      const { holding, release } = stopHold(stopHoldRef.current, np, Date.now());
      if (release) stopHoldRef.current = 0;
      if (np == null || holding) return;
      setNowPlaying(held(np));
      const p = pendingRef.current;
      if (!p) return;
      const { failed, clear } = pendingOutcome(np, p, Date.now());
      if (failed) setGaveUp(p);
      if (clear) setPending(null);
    },
    [held]
  );

  // Optimistically show a station as starting the instant the user taps it, so the
  // UI reacts immediately and keeps that station on screen through wake + buffering.
  // station: { name, tuneInId?, logo?, track?, artist? }.
  // Returns the pending target, so a failed request can withdraw its own and no other.
  const playOptimistic = useCallback((station: PlayTarget | null): Pending | null => {
    if (!station) return null;
    stopHoldRef.current = 0;
    setLastPicked({
      name: station.name || '',
      logo: station.logo || '',
      tuneInId: station.tuneInId || null,
    });
    const next = pendingFor(station, shownRef.current);
    setPending(next);
    return next;
  }, []);

  // Stop: drop any pending target and show idle right away (the box follows shortly).
  const stopOptimistic = useCallback(() => {
    stopHoldRef.current = Date.now();
    setPending(null);
    setNowPlaying({ standby: true });
  }, []);

  // Drop the pending target (e.g. when the play request itself failed), so the
  // UI stops showing "starting" for a station that was never asked to play. Given the
  // target a request set, only that one goes: a newer tap's target stays.
  const cancelPending = useCallback(
    (which?: Pending | null) => setPending((p) => (which === undefined || p === which ? null : p)),
    []
  );

  // A new speaker starts from nothing.
  const reset = useCallback(() => {
    setNowPlaying(null);
    setPending(null);
    setLastPicked(null);
    setGaveUp(null);
  }, []);
  const releaseStopHold = useCallback(() => {
    stopHoldRef.current = 0;
  }, []);

  return {
    nowPlaying,
    pending,
    gaveUp,
    lastPicked,
    shownRef,
    applyNowPlaying,
    playOptimistic,
    stopOptimistic,
    cancelPending,
    reset,
    releaseStopHold,
    flipPlayStatus,
  };
}
