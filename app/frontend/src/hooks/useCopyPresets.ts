// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState } from 'react';
import { getPresets, getSettings } from '../lib/api';
import { useI18n, type TranslateFn } from '../lib/i18n';
import {
  alarmAfterCopy,
  copyable,
  copyChanges,
  replacePresets,
  type PresetsWritten,
  type Slots,
} from '../lib/presets';
import { spotifyStatus, statusView } from '../lib/spotify';
import type { AlarmConfig, Preset } from '../lib/types';
import { refreshResource } from './speaker/store';
import { useNotify } from './useNotify';
import { speakerArg, type Room } from './useRooms';

// What a speaker holds before the copy.
interface Held {
  presets: Slots;
  alarm: AlarmConfig;
  // Whether Spotify plays there; false when it could not say.
  spotify: boolean;
}

// How the copy to a speaker went, and what it held before, for its Undo.
interface Outcome {
  written: PresetsWritten;
  before: Slots;
  // Set once Undo ran: how putting the old presets back went.
  undone?: PresetsWritten;
  undoing?: boolean;
}

export interface CopyTarget {
  room: Room;
  state: 'reading' | 'silent' | 'same' | 'changes';
  // The slots the copy changes there.
  changes: number[];
  // The alarm there, when it plays another preset after the copy.
  alarm: { time: string; plays: Preset } | null;
  // A Spotify preset goes there, and that speaker is not linked to Spotify.
  linkSpotify: boolean;
  picked: boolean;
  outcome: Outcome | null;
}

export interface CopyPresets {
  targets: CopyTarget[];
  phase: 'pick' | 'copying' | 'done';
  // The filled slots here that no other speaker can take.
  left: number[];
  toggle: (id: string) => void;
  copy: () => Promise<void>;
  undo: (id: string) => Promise<void>;
}

// "#1, #3"
export const slotList = (slots: readonly number[]): string => slots.map((s) => `#${s}`).join(', ');

// How a copy or its Undo went, a line for each kind of result.
export function writtenLines(
  { done, failed, changed }: PresetsWritten,
  t: TranslateFn,
  undone = false
): string[] {
  return [
    ...(done.length > 0
      ? [t(undone ? 'copyPresetsUndone' : 'copyPresetsDone', { slots: slotList(done) })]
      : []),
    ...(failed.length > 0
      ? [t(undone ? 'copyPresetsUndoFailed' : 'copyPresetsFailed', { slots: slotList(failed) })]
      : []),
    ...changed.map((slot) => t('presetChanged', { slot })),
  ];
}

// Everything a row says of a speaker; null when it did not answer.
async function readHeld(speaker: string): Promise<Held | null> {
  const [presets, settings, spotify] = await Promise.all([
    getPresets(speaker),
    getSettings(speaker),
    spotifyStatus(speaker).then(
      (s) => ['ready', 'connecting'].includes(statusView(s)),
      () => false
    ),
  ]);
  return presets && settings ? { presets, alarm: settings.alarm, spotify } : null;
}

// One speaker's row: what the copy would change on it.
function targetOf(
  room: Room,
  from: Slots,
  held: Held | null | undefined
): Omit<CopyTarget, 'picked' | 'outcome'> {
  const nothing = { room, changes: [], alarm: null, linkSpotify: false };
  if (!room.online || held === null) return { ...nothing, state: 'silent' };
  if (!held) return { ...nothing, state: 'reading' };
  const changes = copyChanges(from, held.presets);
  if (changes.length === 0) return { ...nothing, state: 'same' };
  const plays = alarmAfterCopy(held.alarm, from, held.presets);
  return {
    room,
    state: 'changes',
    changes,
    alarm: plays && { time: held.alarm.time, plays },
    linkSpotify: !held.spotify && changes.some((slot) => from[slot - 1]?.source === 'SPOTIFY'),
  };
}

// Reads each speaker once, as soon as it is reachable.
function useHeld(rooms: readonly Room[]): Partial<Record<string, Held | null>> {
  const [held, setHeld] = useState<Partial<Record<string, Held | null>>>({});
  const asked = useRef(new Set<string>());
  useEffect(() => {
    for (const room of rooms) {
      if (!room.online || asked.current.has(room.id)) continue;
      asked.current.add(room.id);
      void readHeld(speakerArg(room)).then((read) => setHeld((h) => ({ ...h, [room.id]: read })));
    }
  }, [rooms]);
  return held;
}

// Puts `wanted` where a speaker holds `expected`, and has the page read its presets anew.
async function write(
  room: Room,
  slots: readonly number[],
  presets: { expected: Slots; wanted: Slots }
): Promise<PresetsWritten> {
  const speaker = speakerArg(room);
  const written = await replacePresets(speaker, slots, presets);
  void refreshResource('presets', speaker);
  return written;
}

// Undo: what a speaker held before, on the slots the copy of `copied` may have changed.
const putBack = async (
  room: Room,
  { written, before }: Outcome,
  copied: Slots
): Promise<PresetsWritten> =>
  write(
    room,
    [...written.done, ...written.failed].sort((a, b) => a - b),
    { expected: copied, wanted: before }
  );

// The results of several speakers as one text, for the toast.
const say = (
  results: readonly { room: Room; written: PresetsWritten }[],
  t: TranslateFn,
  undone = false
): string =>
  results
    .map(({ room, written }) => `${room.name}: ${writtenLines(written, t, undone).join('. ')}`)
    .join('\n');

// Copying this speaker's presets (`from`) to others: what it changes on each, the copy to the
// picked ones, and an Undo for each. It lives as long as the sheet that shows it: a copy that
// ends after the sheet closed says so in the page's toast.
export function useCopyPresets(from: Slots, rooms: readonly Room[]): CopyPresets {
  const { t } = useI18n();
  const notify = useNotify();
  const held = useHeld(rooms);
  const [picked, setPicked] = useState<readonly string[]>([]);
  const [phase, setPhase] = useState<CopyPresets['phase']>('pick');
  const [outcomes, setOutcomes] = useState<Partial<Record<string, Outcome>>>({});
  // What was copied: the presets here may change while the results are on screen.
  const copied = useRef<Slots>(from);
  const shown = useRef(true);
  useEffect(() => {
    shown.current = true;
    return () => {
      shown.current = false;
    };
  }, []);

  const targets = rooms.map((room) => ({
    ...targetOf(room, from, held[room.id]),
    picked: picked.includes(room.id),
    outcome: outcomes[room.id] ?? null,
  }));

  const copy = async () => {
    const chosen = targets.filter((target) => target.picked && target.state === 'changes');
    if (phase !== 'pick' || chosen.length === 0) return;
    copied.current = from;
    setPhase('copying');
    const results = await Promise.all(
      chosen.map(async ({ room, changes }) => {
        const before = held[room.id]?.presets ?? [];
        const written = await write(room, changes, { expected: before, wanted: from });
        return { room, written, before };
      })
    );
    if (shown.current) {
      setOutcomes(Object.fromEntries(results.map((r) => [r.room.id, r])));
      setPhase('done');
      return;
    }
    const undoAll = async () => {
      const undone = await Promise.all(
        results.map(async (r) => ({ room: r.room, written: await putBack(r.room, r, from) }))
      );
      notify?.(say(undone, t, true));
    };
    const any = results.some((r) => r.written.done.length > 0);
    const takeBack = () => {
      void undoAll();
    };
    notify?.(say(results, t), any ? takeBack : undefined);
  };

  const undo = async (id: string) => {
    const room = rooms.find((r) => r.id === id);
    const outcome = outcomes[id];
    if (!room || !outcome || outcome.undoing === true || outcome.undone) return;
    setOutcomes((o) => ({ ...o, [id]: { ...outcome, undoing: true } }));
    const undone = await putBack(room, outcome, copied.current);
    setOutcomes((o) => ({ ...o, [id]: { ...outcome, undone } }));
    if (!shown.current) notify?.(say([{ room, written: undone }], t, true));
  };

  return {
    targets,
    phase,
    left: copyable(from).cannot,
    toggle: (id) =>
      setPicked((p) => (p.includes(id) ? p.filter((other) => other !== id) : [...p, id])),
    copy,
    undo,
  };
}
