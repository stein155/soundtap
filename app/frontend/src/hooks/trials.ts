// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useSyncExternalStore } from 'react';
import { getTrial } from '../lib/api';
import { failureText } from '../lib/failure';
import type { TranslateFn } from '../lib/i18n';
import { speakerArg } from './rooms/household';
import type { Room } from './useRooms';
import { usePageVisible } from './usePageVisible';

// The speakers that wait for their owner's word that SoundTap works on them (ADR 0145), held
// once for the whole page by speaker (as speakerArg names it).
// Which speaker's question is on show is kept here as well, so a notice on any page opens it.
export interface Waiting {
  // When it goes back by itself; null on a speaker that cannot, which stays as it is.
  readonly endsAt: number | null;
}

export interface Shown {
  readonly speaker: string;
  // The speaker's name once it is on its way back to the software it had: the question is
  // answered, and the speaker soon gone from the household.
  readonly left?: string;
}

let trials: ReadonlyMap<string, Waiting> = new Map();
let shown: Shown | null = null;
// The speaker the owner just put SoundTap on: its question shows by itself, once.
let expected: { ip: string; id: string } | 'self' | null = null;
// When that speaker first said that it has no question.
let expectedNo: number | null = null;
let turn = 0;
// Read, and answered that it has no question, and when: not asked again for a while. That answer
// can be too early: a speaker still starting up, or a gateway that does not know it yet.
const settled = new Map<string, number>();
const SETTLED_MS = 10 * 60_000;
const EXPECTED_MS = 5 * 60_000;
const listeners = new Set<() => void>();

const notify = () => listeners.forEach((l) => l());
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
};

function setTrial(speaker: string, waiting: Waiting | null): void {
  const known = trials.get(speaker) ?? null;
  if (known === waiting || (waiting !== null && known?.endsAt === waiting.endsAt)) return;
  const next = new Map(trials);
  if (waiting === null) next.delete(speaker);
  else next.set(speaker, waiting);
  trials = next;
  // Answered elsewhere, or over: nothing left to ask.
  if (waiting === null && shown?.speaker === speaker && shown.left === undefined) shown = null;
  notify();
}

// Asks the speaker where its trial stands: whether it waits for an answer, null when it did not
// say.
export async function readTrial(speaker: string): Promise<boolean | null> {
  const trial = (await getTrial(speaker)) ?? null;
  if (trial === null) return null;
  if (trial.active) settled.delete(speaker);
  else settled.set(speaker, Date.now());
  const endsAt = trial.noWayBack === true ? null : Date.now() + trial.secondsLeft * 1000;
  setTrial(speaker, trial.active ? { endsAt } : null);
  return trial.active;
}

export function openTrial(speaker: string): void {
  shown = { speaker };
  notify();
}

export function closeTrial(): void {
  shown = null;
  notify();
}

// The owner said that it works: no question any more.
export function trialKept(speaker: string): void {
  settled.set(speaker, Date.now());
  setTrial(speaker, null);
}

// The speaker goes back: the question makes way for what happens now.
export function trialLeft(speaker: string, name: string): void {
  shown = { speaker, left: name };
  setTrial(speaker, null);
  notify();
}

// SoundTap was just put on this speaker, or on the one that serves this page: if it asks its
// question, that opens by itself.
export function expectTrial(speaker: { ip: string; deviceID: string } | 'self'): void {
  expected = speaker === 'self' ? speaker : { ip: speaker.ip, id: speaker.deviceID.toUpperCase() };
  expectedNo = null;
  turn += 1;
  notify();
}

const isExpected = (room: Room): boolean => {
  if (expected === null) return false;
  if (expected === 'self') return room.self;
  return room.ip === expected.ip || (expected.id !== '' && room.id.toUpperCase() === expected.id);
};

// For tests, between them. Nobody is told: what is on screen is about to be taken down.
export function resetTrials(): void {
  trials = new Map();
  shown = null;
  expected = null;
  expectedNo = null;
  turn = 0;
  settled.clear();
}

export const useTrials = (): ReadonlyMap<string, Waiting> =>
  useSyncExternalStore(subscribe, () => trials);

// This speaker's open question; null when it asks nothing.
export const useTrial = (speaker: string): Waiting | null =>
  useSyncExternalStore(subscribe, () => trials.get(speaker) ?? null);

export const useShownTrial = (): Shown | null => useSyncExternalStore(subscribe, () => shown);
export const shownTrial = (): Shown | null => shown;

// Whether the owner just sent this speaker back to the software it had: away on purpose.
export function useGoingBack(room: Room | null): boolean {
  const now = useShownTrial();
  return now?.left !== undefined && room !== null && now.speaker === speakerArg(room);
}

export const codeOf = (err: unknown): unknown =>
  typeof err === 'object' && err !== null && 'code' in err ? err.code : undefined;

// Whether the speaker says that there is no question (any more): it was answered on another
// phone, or its time ran out.
export const alreadyAnswered = (err: unknown): boolean => codeOf(err) === 'conflict';

// What a refused update says. One refused because this start is not confirmed yet waits, on an
// untested model, for the owner's answer: then it points to the question.
export async function updateFailure(
  err: unknown,
  speaker: string,
  fallback: string,
  t: TranslateFn
): Promise<string> {
  const asks = codeOf(err) === 'boot_unconfirmed' && (await readTrial(speaker)) === true;
  return asks ? t('trialUpdates') : failureText(err, fallback, t);
}

// An answer given on another phone, or the time itself, ends a trial without a word to this page.
const POLL_MS = 60_000;

async function askOne(speaker: string, wanted: boolean): Promise<void> {
  const active = await readTrial(speaker);
  if (active === null || !wanted) return;
  if (!active) {
    // Perhaps too early to say, so it is asked again for a while.
    expectedNo ??= Date.now();
    if (Date.now() - expectedNo >= EXPECTED_MS) expected = null;
    return;
  }
  // Never in place of a question on show: the owner may be about to answer that one.
  if (shown !== null) return;
  expected = null;
  openTrial(speaker);
}

const isSettled = (speaker: string): boolean =>
  Date.now() - (settled.get(speaker) ?? -SETTLED_MS) < SETTLED_MS;

// The time ran out and the speaker is away: it went back by itself. A question on show says so.
function dropOverdue(rooms: readonly Room[]): void {
  for (const [speaker, { endsAt }] of trials) {
    const room = rooms.find((r) => speakerArg(r) === speaker);
    if (endsAt === null || Date.now() < endsAt || room?.online === true) continue;
    if (shown?.speaker === speaker) trialLeft(speaker, room?.name || 'SoundTap');
    else setTrial(speaker, null);
  }
}

// Asks every speaker once it is there, and one that has a question again every minute. The
// answers land in the store above.
export function useTrialWatch(rooms: readonly Room[]): void {
  const visible = usePageVisible();
  const here = rooms.filter((r) => r.online);
  const ask = useEffectEvent(() => {
    dropOverdue(rooms);
    for (const room of here) {
      const wanted = isExpected(room);
      if (wanted || !isSettled(speakerArg(room))) void askOne(speakerArg(room), wanted);
    }
  });
  // A speaker that was away may come back with a question, or without one.
  const online = here.map(speakerArg).join('\n');
  const expecting = useSyncExternalStore(subscribe, () => turn);
  const forget = useEffectEvent(() => {
    for (const speaker of settled.keys())
      if (!here.some((r) => speakerArg(r) === speaker)) settled.delete(speaker);
  });
  // Behind another page a speaker can go and come back unseen.
  useEffect(() => {
    if (visible) settled.clear();
  }, [visible]);
  useEffect(() => {
    if (!visible) return undefined;
    forget();
    ask();
    const timer = setInterval(ask, POLL_MS);
    return () => clearInterval(timer);
  }, [visible, online, expecting]);
}
