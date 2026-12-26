// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useRef, useState } from 'react';
import { getJSON, sendWithin } from '../../../lib/api/http';
import { noConnection } from '../../../lib/base';
import { useI18n } from '../../../lib/i18n';
import {
  follow,
  ProgressStalled,
  RESTART_WAIT_MS,
  until,
  viaNetwork,
  type Phase,
} from '../../../lib/install/network';
import { parseClock, parseUpdate, type StockSpeaker } from '../../../lib/install/stock';
import { installT, type InstallKey, type InstallT } from '../../../native/install/messages';

// A SoundTouch that still runs Bose's software, as this speaker's search found it. id: once
// SoundTap runs on it, the id it goes by among the speakers (its serial, where Bose's software
// told its MAC).
export interface Found extends StockSpeaker {
  ip: string;
  id?: string | undefined;
}

// Where the page is (design: Speaker toevoegen): its start, searching, what it found,
// nothing found, the question, the install, its end, or the way to setup mode.
export type Step =
  | { kind: 'start' }
  | { kind: 'search' }
  | { kind: 'list'; found: Found[] }
  | { kind: 'none' }
  | { kind: 'confirm'; speaker: Found }
  | { kind: 'run'; speaker: Found; percent: number; status: InstallKey }
  | { kind: 'done'; speaker: Found }
  | { kind: 'stalled'; speaker: Found }
  | { kind: 'offline'; speaker: Found }
  | { kind: 'failed'; speaker: Found; clock: boolean; why?: InstallKey | undefined }
  | { kind: 'setup' };

// The one figure the install shows, from Bose's own status: its percent and, in plain
// words, what it does now.
function shown(phase: Phase): { percent: number; status: InstallKey } {
  if (phase.kind !== 'http') return { percent: 0, status: 'preparing' };
  const byState: Record<string, InstallKey> = {
    downloading: 'downloading',
    authenticating: 'installing',
    installing: 'installing',
    completed: 'restarting',
  };
  return { percent: phase.percent, status: byState[phase.state] ?? 'preparing' };
}

export const SEARCH_TIMEOUT_MS = 20000;

// The speaker that answered first, by its id. Every later request goes to it through the
// household proxy, so a soundtap.local that moves to another speaker mid-install still
// reaches the one that searched and installs. '' when it did not say.
async function holder(): Promise<string> {
  try {
    return (await getJSON<{ id?: string }>('/api/info', '')).id ?? '';
  } catch {
    return '';
  }
}

// The speaker's own search finds speakers with Bose's software on its Wi-Fi; it is busy
// for a moment when another page searches too.
async function search(via: string): Promise<Found[]> {
  for (let tries = 0; ; tries += 1) {
    try {
      // eslint-disable-next-line no-await-in-loop -- one search at a time
      return await getJSON<Found[]>('/api/stock', via, SEARCH_TIMEOUT_MS);
    } catch (err) {
      if (tries >= 2) throw err;
      // eslint-disable-next-line no-await-in-loop -- wait for the other search
      await new Promise<void>((r) => {
        setTimeout(r, 3000);
      });
    }
  }
}

interface InstallStatus {
  xml: string;
  retained?: boolean;
  starting?: boolean;
  // The start the speaker runs apart from the request that confirmed it.
  stage?: 'verifying' | 'starting' | 'started' | 'failed';
  percent?: number;
  reason?: string;
}

export class ContactLost extends Error {}

// The speaker could not start the install, and why, in the wizard's words.
const WHY: Record<string, InstallKey> = {
  release: 'whyRelease',
  model: 'whyNotYet',
  changed: 'whyChanged',
};
const startFailed = (reason = ''): Error => Object.assign(new Error('start failed'), { reason });
export const whyFailed = (err: unknown): InstallKey | undefined =>
  err instanceof Error && 'reason' in err && typeof err.reason === 'string'
    ? (WHY[err.reason] ?? 'logRefused')
    : undefined;
const running = (s: InstallStatus): boolean => s.stage === 'verifying' || s.stage === 'starting';

function noResponse(err: unknown): boolean {
  return (
    err instanceof Error &&
    !('status' in err) &&
    (noConnection(err) || err.name === 'AbortError' || err.name === 'TimeoutError')
  );
}

// Only retry reads. A missed response to the start request may still mean it was accepted.
async function readStatus<T>(path: string, cancelled: () => boolean, via = ''): Promise<T> {
  const end = Date.now() + 60_000;
  do {
    try {
      // eslint-disable-next-line no-await-in-loop -- one read at a time
      return await getJSON<T>(path, via);
    } catch (err) {
      if (!noResponse(err)) throw err;
      if (cancelled() || Date.now() >= end) break;
      // eslint-disable-next-line no-await-in-loop -- leave time for Wi-Fi to recover
      await new Promise<void>((resolve) => {
        setTimeout(resolve, 3000);
      });
    }
  } while (!cancelled() && Date.now() < end);
  throw new ContactLost();
}

// Waits for SoundTap to answer on the speaker; done, it gives the name SoundTap kept for it
// and the id it goes by.
async function restart(
  path: string,
  gone: () => boolean,
  named: (name: string, id?: string) => void,
  via: string
): Promise<'done' | 'failed'> {
  const last = { answered: false };
  const back = await until({ cancelled: gone }, RESTART_WAIT_MS, async () => {
    const reply = await readStatus<{
      done: boolean;
      answered?: boolean;
      name?: string;
      id?: string;
    }>(`${path}?restart=true`, gone, via);
    last.answered = reply.answered ?? true;
    if (reply.done && reply.name) named(reply.name, reply.id);
    return reply.done;
  });
  if (!back && !last.answered) throw new ContactLost();
  return back ? 'done' : 'failed';
}

// The speaker answers at once and goes on verifying SoundTap; true when it says so.
// untested: the owner said yes to the extra question about a model SoundTap has not run on yet.
async function startOnce(path: string, via: string, untested: boolean): Promise<boolean> {
  try {
    // A speaker on an older build answers only once Bose took the request.
    const reply = await sendWithin(path, 'POST', {
      body: { confirm: true, ...(untested && { untested }) },
      speaker: via,
      timeoutMs: RESTART_WAIT_MS,
    });
    return (
      typeof reply === 'object' && reply !== null && 'stage' in reply && reply.stage === 'verifying'
    );
  } catch (err) {
    if (noResponse(err)) throw new ContactLost();
    throw err;
  }
}

// Installs SoundTap on a found speaker through this speaker: Bose's software downloads it
// from the update feed, as the installer script has it do.
export async function install(
  p: Found,
  t: InstallT,
  gone: () => boolean,
  options: {
    show: (percent: number, status: InstallKey) => void;
    recheck: boolean;
    // The name SoundTap answers with once it runs: the one it kept, not Bose's default; and
    // the id it goes by among the speakers.
    named?: (name: string, id?: string) => void;
    // The speaker every request goes through ('' the one that serves the page).
    via?: string;
  }
): Promise<'done' | 'clock' | 'failed'> {
  const { show, recheck, named = () => undefined, via = '' } = options;
  const path = `/api/stock/${encodeURIComponent(p.deviceID)}`;
  const seen = { clock: false };
  const sink = {
    cancelled: gone,
    boundProgress: true,
    phase: (phase: Phase) => {
      const s = shown(phase);
      show(s.percent, s.status);
    },
    log: (line: string) => {
      if (line === t('logClockLate')) seen.clock = true;
    },
  };
  const read = async () => readStatus<InstallStatus>(path, gone, via);
  // Until Bose has the request: the speaker's own check of SoundTap, then Bose's answer.
  // Gives the status once it is past that.
  const started = async (from: InstallStatus): Promise<InstallStatus> => {
    let s = from;
    /* eslint-disable no-await-in-loop -- one read at a time */
    while (running(s) && !gone()) {
      if (s.stage === 'verifying') show(s.percent ?? 0, 'verifying');
      else show(0, 'waitingBose');
      await new Promise<void>((r) => {
        setTimeout(r, 2000);
      });
      s = await read();
    }
    /* eslint-enable no-await-in-loop */
    // Bose already installs (busy): its own progress follows.
    if (s.stage === 'failed' && s.reason !== 'busy') throw startFailed(s.reason);
    return s;
  };
  let initial = await read();
  // A page opened again while the speaker still prepares, or after it could not start.
  if (running(initial) || (recheck && initial.stage === 'failed')) initial = await started(initial);
  const current = parseUpdate(initial.xml);
  const active = current ? current.state !== 'idle' : initial.retained === true;
  // Not a stage 'started' alone: a start Bose took but never ran stays so until a restart.
  const resume = recheck || initial.starting === true || active;
  let first = resume;
  const api = {
    stockInfo: async () => Promise.resolve(p),
    stockClock: async () =>
      parseClock((await getJSON<{ xml: string }>(`${path}?clock=true`, via)).xml),
    startInstall: async () => {
      // An older speaker answers only once Bose took the request.
      if (await startOnce(path, via, p.untested === true)) await started(await read());
      return true;
    },
    updateStatus: async () => {
      if (!first) return parseUpdate((await read()).xml);
      first = false;
      return current;
    },
  };
  const track = resume ? follow : viaNetwork;
  if (!(await track(p.ip, sink, t, api))) return seen.clock ? 'clock' : 'failed';
  show(100, 'restarting');
  return restart(path, gone, named, via);
}

export interface AddSpeakerState {
  step: Step;
  // The install wizard's own words (native/install/messages), in the page's language.
  t: InstallT;
  find: () => void;
  start: (speaker: Found, recheck?: boolean) => void;
  confirm: (speaker: Found) => void;
  setup: () => void;
}

export function useAddSpeaker(): AddSpeakerState {
  const { lang } = useI18n();
  const t = installT(lang);
  const [step, setStep] = useState<Step>({ kind: 'start' });
  // Asked once, on the first search, and kept for everything after it.
  const via = useRef<Promise<string> | null>(null);
  const gone = useRef(false);
  useEffect(() => {
    gone.current = false;
    return () => {
      gone.current = true;
    };
  }, []);
  const set = useCallback((next: Step) => {
    if (!gone.current) setStep(next);
  }, []);

  const find = useCallback(() => {
    set({ kind: 'search' });
    via.current ??= holder();
    // Gone on to setup mode while it searched, the owner stays there.
    const show = (next: Step) => {
      if (!gone.current) setStep((now) => (now.kind === 'search' ? next : now));
    };
    via.current.then(search).then(
      (found) => show(found.length > 0 ? { kind: 'list', found } : { kind: 'none' }),
      () => show({ kind: 'none' })
    );
  }, [set]);

  const start = (speaker: Found, recheck = false) => {
    set({ kind: 'run', speaker, percent: 0, status: 'preparing' });
    const show = (percent: number, status: InstallKey) => {
      set({ kind: 'run', speaker, percent, status });
    };
    const kept: { name: string; id?: string | undefined } = { name: speaker.name };
    const named = (name: string, id?: string) => {
      kept.name = name;
      kept.id = id;
    };
    const pinned = via.current ?? Promise.resolve('');
    pinned
      .then(async (to) =>
        install(speaker, t, () => gone.current, { show, recheck, named, via: to })
      )
      .then(
        (end) => {
          if (end === 'done') set({ kind: 'done', speaker: { ...speaker, ...kept } });
          else set({ kind: 'failed', speaker, clock: end === 'clock' });
        },
        (err: unknown) => {
          if (err instanceof ContactLost) set({ kind: 'offline', speaker });
          else if (err instanceof ProgressStalled) set({ kind: 'stalled', speaker });
          else if (whyFailed(err))
            set({ kind: 'failed', speaker, clock: false, why: whyFailed(err) });
          else set({ kind: 'failed', speaker, clock: false });
        }
      );
  };

  return {
    step,
    t,
    find,
    start,
    confirm: (speaker: Found) => set({ kind: 'confirm', speaker }),
    setup: () => set({ kind: 'setup' }),
  };
}
