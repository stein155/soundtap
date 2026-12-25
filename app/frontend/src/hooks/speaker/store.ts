// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  getBluetooth,
  getCrashReport,
  getPresets,
  getScenes,
  getSelfTest,
  getSettings,
  getVersion,
} from '../../lib/api';
import type { BluetoothStatus } from '../../lib/api';
import type { CrashReport, Preset, Scene, SelfTest, Settings, VersionInfo } from '../../lib/types';

// The slow-changing reads of one speaker, held once for the whole page: the home page, the
// settings page and the sections inside it read the same entry, so a save or a poll on one
// shows on all of them instead of each keeping its own copy that drifts. Now-playing and
// volume are not here: useSpeaker follows them live, with optimistic holds of its own.
export interface SpeakerResources {
  settings: Settings;
  version: VersionInfo;
  presets: (Preset | null)[];
  bluetooth: BluetoothStatus;
  // The crash the speaker holds for its owner to send or dismiss; report null when none.
  crash: { report: CrashReport | null };
  // What the speaker found when it checked itself after its last update; result null when none.
  selftest: { result: SelfTest | null };
  // The household's scenes; list null on a speaker that has none yet.
  scenes: { list: Scene[] | null };
}
export type ResourceKind = keyof SpeakerResources;

// Read through a function, not a table of the imports: a test that mocks lib/api with only
// the reads it needs must still be able to load this module.
const READ: { [K in ResourceKind]: (speaker: string) => Promise<SpeakerResources[K] | null> } = {
  settings: async (speaker) => getSettings(speaker),
  version: async (speaker) => getVersion(speaker),
  presets: async (speaker) => getPresets(speaker),
  bluetooth: async (speaker) => getBluetooth(speaker),
  crash: async (speaker) => ({ report: await getCrashReport(speaker) }),
  selftest: async (speaker) => ({ result: await getSelfTest(speaker) }),
  scenes: async (speaker) => getScenes(speaker),
};

// undefined until the first answer; null when the speaker did not answer and nothing it
// said before is known. A failed read after a good one keeps the good one.
export type Held<K extends ResourceKind> = SpeakerResources[K] | null | undefined;

interface Entry<T> {
  value: T | null | undefined;
  // Monotonic per entry: only the newest read may land, so a slow answer can never
  // overwrite a newer one (a poll sent before a "forget", a read before a save).
  seq: number;
  inflight: Promise<boolean> | null;
  listeners: Set<() => void>;
}

// One map per kind, by speaker: each holds its own kind's value.
type Entries = { [K in ResourceKind]: Map<string, Entry<SpeakerResources[K]>> };
const entries: Entries = {
  settings: new Map(),
  version: new Map(),
  presets: new Map(),
  bluetooth: new Map(),
  crash: new Map(),
  selftest: new Map(),
  scenes: new Map(),
};
const held = <K extends ResourceKind>(kind: K): Entries[K] => entries[kind];

function entry<K extends ResourceKind>(kind: K, speaker: string): Entry<SpeakerResources[K]> {
  const map = held(kind);
  let e = map.get(speaker);
  if (!e) {
    e = { value: undefined, seq: 0, inflight: null, listeners: new Set() };
    map.set(speaker, e);
  }
  return e;
}

function publish<T>(e: Entry<T>, value: T | null) {
  e.value = value;
  e.listeners.forEach((l) => l());
}

export function snapshot<K extends ResourceKind>(kind: K, speaker: string): Held<K> {
  return held(kind).get(speaker)?.value;
}

// Reads the speaker now; resolves whether it answered. Every caller of a fresh read gets
// one: a read that started earlier may have been answered before what the caller changed.
export async function refreshResource(kind: ResourceKind, speaker: string): Promise<boolean> {
  return readInto(kind, entry(kind, speaker), speaker);
}

// The read behind refreshResource, into the entry of its own kind.
async function readInto<K extends ResourceKind>(
  kind: K,
  e: Entry<SpeakerResources[K]>,
  speaker: string
): Promise<boolean> {
  e.seq += 1;
  const { seq } = e;
  const read = READ[kind](speaker).then(
    (value) => {
      if (seq !== e.seq || held(kind).get(speaker) !== e) return value !== null;
      if (value !== null || e.value === undefined) publish(e, value);
      return value !== null;
    },
    () => false
  );
  const done = read.finally(() => {
    if (e.inflight === done) e.inflight = null;
    forgetUnread(kind, speaker, e);
  });
  e.inflight = done;
  return done;
}

// Reads again only what a page holds: a change made elsewhere (a save, a household
// preference) shows where it is on screen, and costs nothing where it is not.
export function refreshHeld(kind: ResourceKind, speaker: string): void {
  const e = held(kind).get(speaker);
  if (e && e.listeners.size > 0) void refreshResource(kind, speaker);
}

// Reads once: nothing if an answer is held or a read is on its way.
export async function ensureResource(kind: ResourceKind, speaker: string): Promise<boolean> {
  const e = entry(kind, speaker);
  if (e.inflight) return e.inflight;
  if (e.value !== undefined) return e.value !== null;
  return refreshResource(kind, speaker);
}

// Drops whatever read is on its way: an action changed what it would report.
export function discardResource(kind: ResourceKind, speaker: string): void {
  const e = held(kind).get(speaker);
  if (e) {
    e.seq += 1;
    e.inflight = null;
  }
}

// An entry lives while someone reads it: a page opened later reads the speaker again
// rather than trusting what a page closed long ago saw. The scenes stay: Home shows them at
// once when it is back, and reads them again (hooks/useScenes.ts).
function forgetUnread<K extends ResourceKind>(
  kind: K,
  speaker: string,
  e: Entry<SpeakerResources[K]>
) {
  const map = held(kind);
  if (kind === 'scenes') return;
  if (e.listeners.size === 0 && !e.inflight && map.get(speaker) === e) map.delete(speaker);
}

export function subscribeResource(
  kind: ResourceKind,
  speaker: string,
  listener: () => void
): () => void {
  const e = entry(kind, speaker);
  e.listeners.add(listener);
  return () => {
    e.listeners.delete(listener);
    forgetUnread(kind, speaker, e);
  };
}

// For tests: no entry outlives the test that made it.
export function resetSpeakerResources(): void {
  for (const map of Object.values(entries)) map.clear();
}
