// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { clockRight, startInstall, stockClock, stockInfo, updateStatus } from './stock';
import type { UpdateState } from './stock';
import type { InstallKey, InstallT } from '../../native/install/messages';

export interface Network {
  stockClock: typeof stockClock;
  stockInfo: typeof stockInfo;
  startInstall: typeof startInstall;
  updateStatus: typeof updateStatus;
}
const direct: Network = { stockClock, stockInfo, startInstall, updateStatus };

const STATE_KEY: Record<UpdateState, InstallKey> = {
  idle: 'stIdle',
  checking: 'stChecking',
  downloading: 'stDownloading',
  authenticating: 'stAuthenticating',
  installing: 'stInstalling',
  completed: 'stCompleted',
};

// The install as the wizard shows it. 8090 first: Bose's software downloads SoundTap from
// the update feed itself. When that cannot work (no answer, its clock wrong, the request
// refused, or it stays idle), the owner puts the speaker in setup mode and the app sends the
// package to its update page on 17008, showing every step as it happens.
// How SoundTap got on: the speaker downloaded it (8090), or the app sent it (17008).
export type Route = 'network' | 'upload';

export type Phase =
  | { kind: 'reach' }
  | { kind: 'http'; state: UpdateState; percent: number }
  | { kind: 'ap' }
  | { kind: 'fetch'; percent: number }
  | { kind: 'send'; percent: number; sent: number; total: number }
  | { kind: 'restart'; via: Route }
  | { kind: 'join' }
  | { kind: 'done'; ip: string; via: Route }
  | { kind: 'failed'; why: string };

export interface Sink {
  // Only Add Speaker offers a read-only status check after a stall.
  boundProgress?: boolean;
  phase: (p: Phase) => void;
  log: (line: string) => void;
  // True once the owner left the wizard: every loop stops at its next turn.
  cancelled: () => boolean;
}

const TICK_MS = 3000;
const CLOCK_WAIT_MS = 3 * 60_000;
const IDLE_GRACE_MS = 60_000;
// The status asked for in vain this many times in a row, seconds apart, is a restart; a moment
// without Wi-Fi misses one.
const GONE_AFTER = 3;
export const RESTART_WAIT_MS = 20 * 60_000;
const sleep = async (ms: number) =>
  new Promise<void>((r) => {
    setTimeout(r, ms);
  });

/* eslint-disable no-await-in-loop -- poll sequentially with one request in flight */
// Waits until test() holds, up to ms; false when it ran out or was cancelled.
export async function until(
  sink: Pick<Sink, 'cancelled'>,
  ms: number,
  test: () => Promise<boolean>
): Promise<boolean> {
  const end = Date.now() + ms;
  while (!sink.cancelled() && Date.now() < end) {
    if (await test()) return true;
    await sleep(TICK_MS);
  }
  return false;
}

async function clockReady(ip: string, sink: Sink, t: InstallT, api: Network): Promise<boolean> {
  let said = false;
  return until(sink, CLOCK_WAIT_MS, async () => {
    const s = await api.stockClock(ip);
    if (s !== null && clockRight(s, Date.now())) return true;
    if (!said) sink.log(t('logClock'));
    said = true;
    return false;
  });
}

const PROGRESS_WAIT_MS = 5 * 60_000;
export class ProgressStalled extends Error {}

// Earlier phases can reappear while Bose refreshes its status. The highest phase
// and its best percentage survive these regressions.
function progressWatch(enabled: boolean) {
  const order = Object.keys(STATE_KEY);
  let furthest = -1;
  let peak = 0;
  let since = Date.now();
  return (state: UpdateState, percent: number) => {
    const rank = order.indexOf(state);
    if (rank > furthest || (rank === furthest && percent > peak)) {
      furthest = rank;
      peak = percent;
      since = Date.now();
    }
    return enabled && Date.now() - since >= PROGRESS_WAIT_MS;
  };
}

// Follows Bose's own status until the speaker restarts; false when it never started.
export async function follow(
  ip: string,
  sink: Sink,
  t: InstallT,
  api: Pick<Network, 'updateStatus'>
): Promise<boolean> {
  const stalled = progressWatch(sink.boundProgress === true);
  let idleSince = Date.now();
  let shown = '';
  let moved = false;
  let missed = 0;
  while (!sink.cancelled()) {
    const st = await api.updateStatus(ip);
    missed = st === null ? missed + 1 : 0;
    if (missed >= GONE_AFTER || (moved && st?.state === 'idle') || st?.state === 'completed') {
      sink.log(t('logGone'));
      return true;
    }
    if (st === null) {
      // Asked again below: only a speaker that stays away restarts.
    } else if (st.state !== 'idle' || st.percent > 0) {
      if (stalled(st.state, st.percent)) throw new ProgressStalled(t('stalled'));
      moved = true;
      idleSince = Date.now();
      const label = t('logState', { state: t(STATE_KEY[st.state]), percent: st.percent });
      if (label !== shown) sink.log(label);
      shown = label;
      sink.phase({ kind: 'http', state: st.state, percent: st.percent });
    } else if (Date.now() - idleSince > IDLE_GRACE_MS) {
      sink.log(t('logStuck'));
      return false;
    }
    await sleep(TICK_MS);
  }
  return false;
}

export async function viaNetwork(
  ip: string,
  sink: Sink,
  t: InstallT,
  api: Network = direct
): Promise<boolean> {
  sink.phase({ kind: 'reach' });
  const info = await api.stockInfo(ip);
  if (!info) {
    sink.log(t('logNoReach', { ip }));
    return false;
  }
  sink.log(t('logReach', { ip }));
  sink.log(t('logSpeaker', { name: info.name, type: info.type }));
  if (!(await clockReady(ip, sink, t, api))) {
    sink.log(t('logClockLate'));
    return false;
  }
  if (sink.cancelled()) return false;
  if (!(await api.startInstall(ip))) {
    sink.log(t('logRefused'));
    return false;
  }
  sink.log(t('logStart'));
  sink.phase({ kind: 'http', state: 'checking', percent: 0 });
  return follow(ip, sink, t, api);
}
