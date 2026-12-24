// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { asDiv, inheritFont, radius, weight } from '../../../ui/tokens';
import { CoverBox, TIMES_H } from './CoverBox';
import { useI18n } from '../../../lib/i18n';
import { trackPosition, type TrackPosition } from '../../../lib/api/playback';
import { usePageVisible } from '../../../hooks/usePageVisible';

const POLL_MS = 5000;
const TICK_MS = 1000;

// 1:05, or 1:01:05 for an hour or more.
export function clock(ms: number): string {
  const total = Math.floor(ms / 1000);
  const seconds = String(total % 60).padStart(2, '0');
  const minutes = Math.floor(total / 60);
  if (minutes < 60) return `${minutes}:${seconds}`;
  return `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, '0')}:${seconds}`;
}

// Where the speaker is in the track, read every few seconds and counted on in between while
// it plays; null while it has not said, or for another track it has not said yet.
function useTrackPosition({
  speaker,
  playing,
  track,
  readKey,
  moved = 0,
}: Omit<Props, 'label' | 'children'>): TrackPosition | null {
  const [time, setTime] = useState<TrackPosition | null>(null);
  // Another track: the last one's length and place no longer hold, so show nothing until
  // the speaker tells the new ones (a pause or play keeps them).
  const [shownTrack, setShownTrack] = useState(track);
  if (track !== shownTrack) {
    setShownTrack(track);
    setTime(null);
  }
  // A skip shows at once, before the speaker has said where it went.
  const [shownMoved, setShownMoved] = useState(moved);
  if (moved !== shownMoved) {
    setShownMoved(moved);
    setTime((p) => {
      const at = Math.max(0, (p?.positionMs ?? 0) + moved - shownMoved);
      return p && { ...p, positionMs: Math.min(at, p.durationMs) };
    });
  }
  // Moves on with every new read: an answer for the speaker or track before, or for the
  // place before a skip, does not count.
  const reads = useRef(0);
  // A hidden page does not ask; shown again, it reads the place at once.
  const visible = usePageVisible();
  const load = useCallback(() => {
    const readsThen = reads.current;
    trackPosition(speaker).then(
      (p) => {
        if (readsThen === reads.current) setTime(p);
      },
      () => undefined
    );
  }, [speaker]);
  useEffect(() => {
    reads.current += 1;
  }, [moved]);
  useEffect(() => {
    if (!visible) return undefined;
    reads.current += 1;
    load();
    const id = setInterval(load, POLL_MS);
    return () => clearInterval(id);
  }, [load, track, readKey, visible]);
  useEffect(() => {
    if (!playing) return undefined;
    const id = setInterval(() => {
      setTime((p) => p && { ...p, positionMs: Math.min(p.positionMs + TICK_MS, p.durationMs) });
    }, TICK_MS);
    return () => clearInterval(id);
  }, [playing]);
  return time;
}

const hasEnd = (time: TrackPosition | null): time is TrackPosition =>
  time !== null && time.durationMs > 0 && !Number.isNaN(time.durationMs);

const s = StyleSheet.create({
  // The shadow on a box of its own: Android clips a view's own shadow with its overflow.
  shade: {
    ...asDiv,
    borderRadius: radius,
    boxShadow: '0 22px 50px -16px rgba(0, 0, 0, 0.6)',
  },
  frame: {
    ...asDiv,
    position: 'relative',
    overflow: 'hidden',
    borderRadius: radius,
  },
  line: {
    position: 'absolute',
    left: 0,
    right: 0,
    bottom: 0,
    height: 4,
    backgroundColor: 'rgba(0, 0, 0, 0.35)',
  },
  fill: { height: '100%', backgroundColor: '#fff' },
  times: {
    ...asDiv,
    flexDirection: 'row',
    justifyContent: 'space-between',
    height: TIMES_H,
    paddingTop: 6,
    opacity: 0.75,
  },
  time: {
    ...inheritFont,
    ...weight(600),
    fontSize: 11,
    lineHeight: 16,
    fontVariant: ['tabular-nums'],
    color: '#fff',
  },
});

// The artwork as now playing shows it: a square that takes the height the controls leave
// (CoverBox), with how far the track is as a thin line inside its bottom edge and the time
// played and left under it. Only shown, not dragged.
export function ArtFrame({
  time,
  label,
  children,
}: {
  readonly time?: TrackPosition | null | undefined;
  // What the line is called, when that is not a track's.
  readonly label?: string | undefined;
  readonly children: ReactNode;
}): ReactElement {
  const { t } = useI18n();
  const read = time ?? null;
  const timed = hasEnd(read) ? read : null;
  const left = timed ? Math.max(0, timed.durationMs - timed.positionMs) : 0;
  const part = timed ? Math.min(1, timed.positionMs / timed.durationMs) : 0;
  return (
    <CoverBox>
      <View style={s.shade}>
        <View testID="np-frame" style={s.frame}>
          {children}
          {timed && (
            <View
              role="progressbar"
              aria-label={label ?? t('trackPosition')}
              aria-valuenow={timed.positionMs}
              aria-valuemin={0}
              aria-valuemax={timed.durationMs}
              aria-valuetext={`${clock(timed.positionMs)} / ${clock(timed.durationMs)}`}
              style={s.line}
            >
              <View style={[s.fill, { width: `${part * 100}%` }]} />
            </View>
          )}
        </View>
      </View>
      {timed && (
        <View testID="np-times" aria-hidden style={s.times}>
          <Text style={s.time}>{clock(timed.positionMs)}</Text>
          <Text style={s.time}>{`−${clock(left)}`}</Text>
        </View>
      )}
    </CoverBox>
  );
}

interface Props {
  readonly speaker?: string | undefined;
  readonly playing: boolean;
  // What plays, to tell when something else does.
  readonly track: string;
  // Changes with the play status, and when a skip is done, to read the position again at once.
  readonly readKey: string;
  // How far skips have moved it in all, in ms.
  readonly moved?: number;
  readonly label?: string | undefined;
  // The artwork the line runs under.
  readonly children: ReactNode;
}

// The artwork with how far the track is, for what has an end: a stream shows the artwork
// alone.
export function TrackTime({ label, children, ...now }: Props): ReactElement {
  const time = useTrackPosition(now);
  return (
    <ArtFrame time={time} label={label}>
      {children}
    </ArtFrame>
  );
}
