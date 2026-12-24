// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { clearPreset, getPresets, storePreset, storeSpotifyPreset } from './api';
import { refused } from './failure';
import type { AlarmConfig, Preset } from './types';

export type Slots = readonly (Preset | null)[];

// What a preset plays, to tell two apart: a TuneIn id or a stream's address, or a Spotify URI.
// null for an empty one.
export const playsOf = (preset: Preset | null | undefined): string | null =>
  preset ? (preset.tuneInId ?? preset.location) : null;

const at = (slots: Slots, slot: number): Preset | null => slots[slot - 1] ?? null;

// How a preset is stored on a slot: a Spotify list as Spotify, a TuneIn station by its id.
// null for a kind the page cannot store.
export function storing(
  slot: number,
  preset: Preset,
  speaker: string
): (() => Promise<unknown>) | null {
  if (preset.source === 'SPOTIFY') {
    return async () => storeSpotifyPreset(slot, { ...preset, uri: preset.location }, speaker);
  }
  const { tuneInId, name, logo } = preset;
  if (!tuneInId) return null;
  return async () => storePreset(slot, { tuneInId, name, logo }, speaker);
}

const storable = (preset: Preset): boolean => preset.source === 'SPOTIFY' || !!preset.tuneInId;

// The slots of a speaker's presets that can go to another speaker, and the filled ones that
// cannot.
export function copyable(from: Slots): { can: number[]; cannot: number[] } {
  const filled = from.flatMap((p, i) => (p ? [{ slot: i + 1, can: storable(p) }] : []));
  return {
    can: filled.filter((p) => p.can).map((p) => p.slot),
    cannot: filled.filter((p) => !p.can).map((p) => p.slot),
  };
}

// The slots a copy changes on a speaker holding `to`: an empty slot here changes nothing
// there, and neither does one that plays the same already.
export const copyChanges = (from: Slots, to: Slots): number[] =>
  copyable(from).can.filter((slot) => playsOf(at(from, slot)) !== playsOf(at(to, slot)));

// The preset an alarm plays: its own, or the first there is when that one is empty.
const alarmPlays = (alarm: AlarmConfig, slots: Slots): Preset | null =>
  at(slots, alarm.slot) ?? slots.find(Boolean) ?? null;

// What an alarm that is on plays after a copy, when that is something else than now.
export function alarmAfterCopy(alarm: AlarmConfig, from: Slots, to: Slots): Preset | null {
  if (!alarm.enabled) return null;
  const changes = copyChanges(from, to);
  const after = to.map((p, i) => (changes.includes(i + 1) ? at(from, i + 1) : p));
  const next = alarmPlays(alarm, after);
  return playsOf(next) === playsOf(alarmPlays(alarm, to)) ? null : next;
}

// How a change of several presets went, by slot. changed: somebody else changed that one
// meanwhile, so it was left alone.
export interface PresetsWritten {
  done: number[];
  failed: number[];
  changed: number[];
}

// Puts `wanted` on those slots of a speaker, one after another, wherever the slot still holds
// what it is expected to hold. A speaker that stops answering is not asked again for the rest.
export async function replacePresets(
  speaker: string,
  slots: readonly number[],
  { expected, wanted }: { expected: Slots; wanted: Slots }
): Promise<PresetsWritten> {
  const now = await getPresets(speaker);
  if (!now) return { done: [], failed: [...slots], changed: [] };
  const result: PresetsWritten = { done: [], failed: [], changed: [] };
  let silent = false;
  for (const slot of slots) {
    const holds = playsOf(at(now, slot));
    const next = at(wanted, slot);
    const store = next ? storing(slot, next, speaker) : async () => clearPreset(slot, speaker);
    if (holds === playsOf(next)) {
      result.done.push(slot);
    } else if (holds !== playsOf(at(expected, slot))) {
      result.changed.push(slot);
    } else if (silent || !store) {
      result.failed.push(slot);
    } else {
      try {
        // eslint-disable-next-line no-await-in-loop -- the speaker saves one preset at a time
        await store();
        result.done.push(slot);
      } catch (err) {
        silent = !refused(err);
        result.failed.push(slot);
      }
    }
  }
  return result;
}
