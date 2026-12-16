// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useRef, useState } from 'react';
import { getJSON, sendWithin } from '../../../lib/api/http';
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

// A SoundTouch that still runs Bose's software, as this speaker's search found it.
export interface Found extends StockSpeaker {
  ip: string;
}

// Where the page is (design: Speaker toevoegen): searching, what it found, nothing found,
// the question, the install, its end, or the way to setup mode.
export type Step =
  | { kind: 'search' }
  | { kind: 'list'; found: Found[] }
  | { kind: 'none' }
  | { kind: 'confirm'; speaker: Found }
  | { kind: 'run'; speaker: Found; percent: number; status: InstallKey }
  | { kind: 'done'; speaker: Found }
  | { kind: 'stalled'; speaker: Found }
  | { kind: 'offline'; speaker: Found }
  | { kind: 'failed'; speaker: Found; clock: boolean }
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

// The speaker's own search finds speakers with Bose's software on its Wi-Fi; it is busy
// for a moment when another page searches too.
async function search(): Promise<Found[]> {
  for (let tries = 0; ; tries += 1) {
    try {
      // eslint-disable-next-line no-await-in-loop -- one search at a time
      return await getJSON<Found[]>('/api/stock', '', 20000);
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
}

export class ContactLost extends Error {}

function noResponse(err: unknown): boolean {
  return (
    err instanceof Error &&
    !('status' in err) &&
    (err instanceof TypeError || err.name === 'AbortError' || err.name === 'TimeoutError')
  );
}

// Only retry reads. A missed response to the start request may still mean it was accepted.
async function readStatus<T>(path: string, cancelled: () => boolean): Promise<T> {
  const end = Date.now() + 60_000;
  do {
    try {
      // eslint-disable-next-line no-await-in-loop -- one read at a time
      return await getJSON<T>(path, '');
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

// Waits for SoundTap to answer on the speaker; done, it gives the name SoundTap kept for it.
async function restart(
  path: string,
  gone: () => boolean,
  named: (name: string) => void
): Promise<'done' | 'failed'> {
  const last = { answered: false };
  const back = await until({ cancelled: gone }, RESTART_WAIT_MS, async () => {
    const reply = await readStatus<{ done: boolean; answered?: boolean; name?: string }>(
      `${path}?restart=true`,
      gone
    );
    last.answered = reply.answered ?? true;
    if (reply.done && reply.name) named(reply.name);
    return reply.done;
  });
  if (!back && !last.answered) throw new ContactLost();
  return back ? 'done' : 'failed';
}

async function startOnce(path: string): Promise<boolean> {
  try {
    await sendWithin(path, 'POST', {
      body: { confirm: true },
      speaker: '',
      timeoutMs: RESTART_WAIT_MS,
    });
    return true;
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
    // The name SoundTap answers with once it runs: the one it kept, not Bose's default.
    named?: (name: string) => void;
  }
): Promise<'done' | 'clock' | 'failed'> {
  const { show, recheck, named = () => undefined } = options;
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
  const read = async () => readStatus<InstallStatus>(path, gone);
  const initial = await read();
  const current = parseUpdate(initial.xml);
  const active = current ? current.state !== 'idle' : initial.retained === true;
  const resume = recheck || initial.starting === true || active;
  let first = resume;
  const api = {
    stockInfo: async () => Promise.resolve(p),
    stockClock: async () =>
      parseClock((await getJSON<{ xml: string }>(`${path}?clock=true`, '')).xml),
    startInstall: async () => startOnce(path),
    updateStatus: async () => {
      if (!first) return parseUpdate((await read()).xml);
      first = false;
      return current;
    },
  };
  const track = resume ? follow : viaNetwork;
  const started = await track(p.ip, sink, t, api);
  if (!started) return seen.clock ? 'clock' : 'failed';
  show(100, 'restarting');
  return restart(path, gone, named);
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
  const [step, setStep] = useState<Step>({ kind: 'search' });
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
    search().then(
      (found) => set(found.length > 0 ? { kind: 'list', found } : { kind: 'none' }),
      () => set({ kind: 'none' })
    );
  }, [set]);
  useEffect(find, [find]);

  const start = (speaker: Found, recheck = false) => {
    set({ kind: 'run', speaker, percent: 0, status: 'preparing' });
    const show = (percent: number, status: InstallKey) => {
      set({ kind: 'run', speaker, percent, status });
    };
    const kept = { name: speaker.name };
    const named = (name: string) => {
      kept.name = name;
    };
    install(speaker, t, () => gone.current, { show, recheck, named }).then(
      (end) => {
        if (end === 'done') set({ kind: 'done', speaker: { ...speaker, name: kept.name } });
        else set({ kind: 'failed', speaker, clock: end === 'clock' });
      },
      (err: unknown) => {
        if (err instanceof ContactLost) set({ kind: 'offline', speaker });
        else if (err instanceof ProgressStalled) set({ kind: 'stalled', speaker });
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
