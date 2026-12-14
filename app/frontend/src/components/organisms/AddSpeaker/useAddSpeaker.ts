// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useCallback, useEffect, useRef, useState } from 'react';
import { getJSON, sendWithin } from '../../../lib/api/http';
import { useI18n } from '../../../lib/i18n';
import { RESTART_WAIT_MS, until, viaNetwork, type Phase } from '../../../lib/install/network';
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

// Installs SoundTap on a found speaker through this speaker: Bose's software downloads it
// from the update feed, as the installer script has it do.
async function install(
  p: Found,
  t: InstallT,
  gone: () => boolean,
  show: (percent: number, status: InstallKey) => void
): Promise<'done' | 'clock' | 'failed'> {
  const path = `/api/stock/${encodeURIComponent(p.deviceID)}`;
  const seen = { clock: false };
  const sink = {
    cancelled: gone,
    phase: (phase: Phase) => {
      const s = shown(phase);
      show(s.percent, s.status);
    },
    log: (line: string) => {
      if (line === t('logClockLate')) seen.clock = true;
    },
  };
  const started = await viaNetwork(p.ip, sink, t, {
    stockInfo: async () => Promise.resolve(p),
    stockClock: async () =>
      parseClock((await getJSON<{ xml: string }>(`${path}?clock=true`, '')).xml),
    startInstall: async () => {
      await sendWithin(path, 'POST', {
        body: { confirm: true },
        speaker: '',
        timeoutMs: RESTART_WAIT_MS,
      });
      return true;
    },
    updateStatus: async () => parseUpdate((await getJSON<{ xml: string }>(path, '')).xml),
  });
  if (!started) return seen.clock ? 'clock' : 'failed';
  show(100, 'restarting');
  const back = await until(
    sink,
    RESTART_WAIT_MS,
    async () => (await getJSON<{ done: boolean }>(`${path}?restart=true`, '')).done
  );
  return back ? 'done' : 'failed';
}

export interface AddSpeakerState {
  step: Step;
  // The install wizard's own words (native/install/messages), in the page's language.
  t: InstallT;
  find: () => void;
  start: (speaker: Found) => void;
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

  const start = (speaker: Found) => {
    set({ kind: 'run', speaker, percent: 0, status: 'preparing' });
    install(
      speaker,
      t,
      () => gone.current,
      (percent, status) => set({ kind: 'run', speaker, percent, status })
    ).then(
      (end) => {
        if (end === 'done') set({ kind: 'done', speaker });
        else set({ kind: 'failed', speaker, clock: end === 'clock' });
      },
      () => set({ kind: 'failed', speaker, clock: false })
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
