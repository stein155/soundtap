// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useRef, useState } from 'react';
import {
  findOutputs,
  forgetClient,
  getMultiroom,
  setClientDelay,
  setClientMember,
  setClientVolume,
} from '../../../lib/api/multiroom';
import { createLatestSender } from '../../../lib/latestSender';
import { statusOf } from '../../../lib/failure';
import type { MultiroomClient } from '../../../lib/types';
import { speakerArg } from '../../../hooks/rooms/household';
import { usePageVisible } from '../../../hooks/usePageVisible';
import type { Room } from '../../../hooks/useRooms';
import { OUTPUT_KINDS, OUTPUTS_SHOWN } from './outputsShown';

// How often the list is read again while the group is open: a phone that starts the
// Snapcast app shows up within this.
const POLL_MS = 5000;
// A row just changed here keeps what was set for this long, so a read that left before
// the change does not move the switch or slider back.
const HOLD_MS = 3000;

// The devices forgotten here, by speaker and id, with when the leader said so (Infinity
// until then). A read asked before that may still list one, and does not bring it back; a
// read asked after it is the leader's word on that device again.
class Forgotten {
  private readonly gone = new Map<string, number>();

  public add(key: string): void {
    this.gone.set(key, Infinity);
  }

  public confirmed(key: string): void {
    this.gone.set(key, Date.now());
  }

  public failed(key: string): void {
    this.gone.delete(key);
  }

  // What of speaker's read asked at `asked` is shown.
  public shown(speaker: string, list: MultiroomClient[], asked: number): MultiroomClient[] {
    for (const [key, at] of this.gone) {
      if (at < asked && key.startsWith(`${speaker} `)) this.gone.delete(key);
    }
    return list.filter((r) => !this.gone.has(`${speaker} ${r.id}`));
  }
}

// The sender in map for key, made with call the first time: the latest value wins.
function latest<T>(
  map: Map<string, (v: T) => void>,
  key: string,
  call: (v: T) => Promise<unknown>,
  failed: () => void
): (v: T) => void {
  let send = map.get(key);
  if (!send) {
    send = createLatestSender(call, failed);
    map.set(key, send);
  }
  return send;
}

// A speaker has a deviceId, also on a leader from before kind. An output is left out while
// outputs are not shown.
const isOther = (c: MultiroomClient) =>
  !c.deviceId &&
  c.kind !== 'soundtap' &&
  !c.current &&
  (OUTPUTS_SHOWN || !OUTPUT_KINDS.includes(c.kind));

// What a read brings, except on the rows changed here a moment ago.
function merge(
  read: MultiroomClient[],
  shown: MultiroomClient[] | null,
  touched: Map<string, number>
): MultiroomClient[] {
  const now = Date.now();
  return read.map((row) => {
    const mine = shown?.find((r) => r.id === row.id);
    const recent = (touched.get(row.id) ?? 0) > now - HOLD_MS;
    if (!mine || !recent) return row;
    const { member, percent, muted, delayMs } = mine;
    return { ...row, member, percent, muted, ...(delayMs === undefined ? {} : { delayMs }) };
  });
}

// The rows shown for speaker, kept together with the speaker they came from, so that a list
// from the speaker shown before is never shown for this one.
function useRowsOf(speaker: string) {
  const [read, setRead] = useState<{ speaker: string; rows: MultiroomClient[] } | null>(null);
  const setRows = useCallback(
    (next: (shown: MultiroomClient[] | null) => MultiroomClient[] | null) =>
      setRead((last) => {
        const shown = next(last?.speaker === speaker ? last.rows : null);
        return shown ? { speaker, rows: shown } : null;
      }),
    [speaker]
  );
  return [read?.speaker === speaker ? read.rows : null, setRows] as const;
}

// Whether the leader refused to switch output d on: as many as can play along already do. A
// Bluetooth device is also refused while another one plays, which its row says already.
const tooMany = (d: MultiroomClient, e: unknown, rows: MultiroomClient[]) =>
  !d.member &&
  (d.kind === 'airplay' ||
    d.kind === 'cast' ||
    (d.kind === 'bluetooth' && !rows.some((r) => r.kind === 'bluetooth' && r.member))) &&
  statusOf(e) === 409;

// What useOthers gives: the rows and the calls on them.
export interface OthersCalls {
  readonly others: MultiroomClient[];
  // The output that did not switch on because as many as can are on already.
  readonly full: string | null;
  readonly toggle: (d: MultiroomClient) => void;
  readonly volume: (d: MultiroomClient, percent: number) => void;
  readonly mute: (d: MultiroomClient) => void;
  readonly delay: (d: MultiroomClient, ms: number) => void;
  readonly forget: (d: MultiroomClient) => void;
  // Reads the list again now.
  readonly reload: () => Promise<void>;
}

// The rows of the leader's list that are not SoundTap speakers, with their calls, read
// again every few seconds.
export function useOthers(lead: Room): OthersCalls {
  const speaker = speakerArg(lead);
  const [rows, setRows] = useRowsOf(speaker);
  const touched = useRef(new Map<string, number>());
  const [gone] = useState(() => new Forgotten());
  const [full, setFull] = useState<{ speaker: string; id: string } | null>(null);
  const senders = useRef(new Map<string, (v: { percent: number; muted: boolean }) => void>());
  const delays = useRef(new Map<string, (ms: number) => void>());
  const visible = usePageVisible();
  // The speaker shown now; a read for another one that comes back late is dropped.
  const live = useRef(speaker);
  // When the newest read was asked: one asked before it that answers later is dropped.
  const newest = useRef(0);

  const load = useCallback(async () => {
    // Each read also asks the leader to keep looking for outputs of another kind, so it
    // only looks while this page is open and shows them.
    if (OUTPUTS_SHOWN) void findOutputs(speaker);
    const asked = Date.now();
    newest.current = asked;
    const list = await getMultiroom(speaker);
    if (!list || live.current !== speaker || asked < newest.current) return;
    const kept = gone.shown(speaker, list, asked);
    setRows((shown) => merge(kept, shown, touched.current));
    // An output switched on since, here or elsewhere, no longer needs the reason it was not.
    setFull((f) => (kept.some((r) => r.id === f?.id && r.member) ? null : f));
  }, [speaker, setRows, gone]);

  // Read now and every few seconds, but not while the page is out of sight.
  useEffect(() => {
    live.current = speaker;
    if (!visible) return undefined;
    void load();
    const timer = setInterval(() => {
      void load();
    }, POLL_MS);
    return () => clearInterval(timer);
  }, [load, speaker, visible]);

  const patch = (id: string, over: Partial<MultiroomClient>) => {
    touched.current.set(id, Date.now());
    setRows((shown) => shown?.map((r) => (r.id === id ? { ...r, ...over } : r)) ?? shown);
  };
  // After a call that failed, show what the leader has, not what was set here.
  const again = () => {
    touched.current.clear();
    void load();
  };

  const sendVolume = (id: string, volume: { percent: number; muted: boolean }) => {
    patch(id, volume);
    const call = async (v: typeof volume) => setClientVolume(id, v, speaker);
    latest(senders.current, `${speaker} ${id}`, call, again)(volume);
  };
  const sendDelay = (id: string, delayMs: number) => {
    patch(id, { delayMs });
    const call = async (ms: number) => setClientDelay(id, ms, speaker);
    latest(delays.current, `${speaker} ${id}`, call, again)(delayMs);
  };

  return {
    others: (rows ?? []).filter(isOther),
    full: full?.speaker === speaker ? full.id : null,
    toggle: (d: MultiroomClient) => {
      setFull(null);
      const shown = rows ?? [];
      patch(d.id, { member: !d.member });
      setClientMember(d.id, !d.member, speaker).catch((e: unknown) => {
        if (tooMany(d, e, shown)) setFull({ speaker, id: d.id });
        again();
      });
    },
    volume: (d: MultiroomClient, percent: number) => sendVolume(d.id, { percent, muted: false }),
    mute: (d: MultiroomClient) => sendVolume(d.id, { percent: d.percent, muted: !d.muted }),
    delay: (d: MultiroomClient, ms: number) => sendDelay(d.id, ms),
    forget: (d: MultiroomClient) => {
      const key = `${speaker} ${d.id}`;
      gone.add(key);
      setRows((shown) => shown?.filter((r) => r.id !== d.id) ?? shown);
      void forgetClient(d.id, speaker).then(
        () => gone.confirmed(key),
        () => {
          gone.failed(key);
          again();
        }
      );
    },
    reload: load,
  };
}
