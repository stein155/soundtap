// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  clockRight,
  runsSoundTap,
  SETUP_GATEWAYS,
  startInstall,
  stockClock,
  stockInfo,
  updateStatus,
  uploadOpen,
} from '../../lib/install/stock';
import { fetchStu, sendStu } from './stu';
import type { InstallKey, InstallT } from './messages';
import type { UpdateState } from '../../lib/install/stock';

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
  phase: (p: Phase) => void;
  log: (line: string) => void;
  // True once the owner left the wizard: every loop stops at its next turn.
  cancelled: () => boolean;
}

const TICK_MS = 3000;
const CLOCK_WAIT_MS = 3 * 60_000;
const IDLE_GRACE_MS = 60_000;
const RESTART_WAIT_MS = 20 * 60_000;
// Restarted without Wi-Fi, SoundTap opens its own setup network (named after the speaker,
// starting with "SoundTap") at this address; the phone has to join it. Asked for once the
// speaker stays away this long: soon after an upload through setup mode, whose network is
// gone then, later after the network route (a SoundTouch 20 may join by itself).
const SOUNDTAP_AP = '192.168.42.1';
const JOIN_AFTER_MS = { upload: 60_000, network: 4 * 60_000 } as const;

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

// Waits until test() holds, up to ms; false when it ran out or was cancelled.
async function until(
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

async function clockReady(ip: string, sink: Sink, t: InstallT): Promise<boolean> {
  let said = false;
  return until(sink, CLOCK_WAIT_MS, async () => {
    const s = await stockClock(ip);
    if (s !== null && clockRight(s, Date.now())) return true;
    if (!said) sink.log(t('logClock'));
    said = true;
    return false;
  });
}

// Follows Bose's own status until the speaker restarts; false when it never started.
async function follow(ip: string, sink: Sink, t: InstallT): Promise<boolean> {
  let idleSince = Date.now();
  let shown = '';
  let moved = false;
  while (!sink.cancelled()) {
    const st = await updateStatus(ip);
    if (st === null || (moved && st.state === 'idle') || st.state === 'completed') {
      sink.log(t('logGone'));
      return true;
    }
    if (st.state !== 'idle' || st.percent > 0) {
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

async function viaNetwork(ip: string, sink: Sink, t: InstallT): Promise<boolean> {
  sink.phase({ kind: 'reach' });
  const info = await stockInfo(ip);
  if (!info) {
    sink.log(t('logNoReach', { ip }));
    return false;
  }
  sink.log(t('logReach', { ip }));
  sink.log(t('logSpeaker', { name: info.name, type: info.type }));
  if (!(await clockReady(ip, sink, t))) {
    sink.log(t('logClockLate'));
    return false;
  }
  if (!(await startInstall(ip))) {
    sink.log(t('logRefused'));
    return false;
  }
  sink.log(t('logStart'));
  sink.phase({ kind: 'http', state: 'checking', percent: 0 });
  return follow(ip, sink, t);
}

// The speaker's update page, on its setup network or at its own address.
async function uploadPageNow(ip: string): Promise<string | null> {
  for (const host of [ip, ...SETUP_GATEWAYS].filter(Boolean)) {
    if (await uploadOpen(host)) return host;
  }
  return null;
}

// Waits for a speaker in setup mode: the owner puts it there and joins its network. The
// wizard asks this before anything else for a speaker the search did not find.
export async function findUploadPage(
  ip: string,
  sink: Pick<Sink, 'cancelled'>
): Promise<string | null> {
  let at: string | null = null;
  await until(sink, 30 * 60_000, async () => {
    at = await uploadPageNow(ip);
    return at !== null;
  });
  return at;
}

async function viaSetupMode(ip: string, sink: Sink, t: InstallT): Promise<string | null> {
  let host = await uploadPageNow(ip);
  if (host === null) {
    sink.phase({ kind: 'ap' });
    host = await findUploadPage(ip, sink);
  }
  if (host === null) return null;
  sink.log(t('logUpload', { ip: host }));
  sink.phase({ kind: 'fetch', percent: 0 });
  const stu = await fetchStu((percent) => sink.phase({ kind: 'fetch', percent }));
  sink.log(t('logRelease', { name: stu.name }));
  sink.log(t('logFetched', { mb: (stu.size / 1e6).toFixed(1) }));
  await sendStu(host, stu, (sent, total) =>
    sink.phase({
      kind: 'send',
      percent: total > 0 ? Math.round((sent / total) * 100) : 0,
      sent,
      total,
    })
  );
  sink.log(t('logSent'));
  return host;
}

// ip null: a speaker the app has not found, put in setup mode by the owner; only its update
// page answers then, so the network route is not tried.
export async function install(ip: string | null, sink: Sink, t: InstallT): Promise<void> {
  try {
    let host = ip ?? SETUP_GATEWAYS[0];
    let via: Route = 'network';
    if (ip === null || !(await viaNetwork(ip, sink, t))) {
      via = 'upload';
      if (sink.cancelled()) return;
      const sent = await viaSetupMode(ip ?? '', sink, t);
      if (sent === null) return;
      host = sent;
    }
    sink.phase({ kind: 'restart', via });
    const since = Date.now();
    let asked = false;
    let at: string | null = null;
    await until(sink, RESTART_WAIT_MS, async () => {
      for (const h of new Set([host, ip ?? host, SOUNDTAP_AP])) {
        if (await runsSoundTap(h)) {
          at = h;
          return true;
        }
      }
      if (!asked && Date.now() - since > JOIN_AFTER_MS[via]) {
        asked = true;
        sink.phase({ kind: 'join' });
      }
      return false;
    });
    if (at !== null) {
      sink.log(t('logDone', { ip: at }));
      sink.phase({ kind: 'done', ip: at, via });
    }
  } catch (e) {
    const why = e instanceof Error ? e.message : String(e);
    sink.log(t('logUploadFailed', { why }));
    sink.phase({ kind: 'failed', why });
  }
}
