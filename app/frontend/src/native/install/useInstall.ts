// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useRef, useState } from 'react';
import { install, prepare, setupSpeaker, takes, type Package, type Phase } from './flow';
import type { StockSpeaker } from '../../lib/install/stock';
import type { InstallT } from './messages';

// The install itself, from the owner's yes on: its phase, null before.
export function useInstall(
  t: InstallT,
  stuOf: Package
): { phase: Phase | null; run: (ip: string | null, speaker: StockSpeaker | null) => void } {
  const [phase, setPhase] = useState<Phase | null>(null);
  const stop = useRef(false);
  useEffect(
    () => () => {
      stop.current = true;
    },
    []
  );
  const run = (ip: string | null, speaker: StockSpeaker | null): void => {
    stop.current = false;
    setPhase({ kind: 'reach' });
    const sink = { phase: setPhase, log: () => undefined, cancelled: () => stop.current };
    void takes(speaker, sink, t, ip === null ? stuOf : null).then(async (ok) => {
      if (ok) await install(ip, sink, t, stuOf);
    });
  };
  return { phase, run };
}

// A speaker the search did not find: first the download and the way to setup mode, and only
// once it answers there the question whether SoundTap may replace Bose's software. The phase
// is null once it does, and speaker is what it then tells about itself.
export function usePrepare(
  unseen: boolean,
  t: InstallT,
  stuOf: Package
): { phase: Phase | null; speaker: StockSpeaker | null; run: () => void } {
  const [phase, setPhase] = useState<Phase | null>(unseen ? { kind: 'fetch', percent: 0 } : null);
  const [speaker, setSpeaker] = useState<StockSpeaker | null>(null);
  const left = useRef(false);
  const run = (): void => {
    const cancelled = (): boolean => left.current;
    void prepare({ phase: setPhase, cancelled }, t, stuOf).then(async (ready) => {
      if (!ready) return;
      const told = await setupSpeaker();
      if (cancelled()) return;
      setSpeaker(told);
      setPhase(null);
    });
  };
  const start = useEffectEvent(run);
  useEffect(() => {
    left.current = false;
    if (unseen) start();
    return () => {
      left.current = true;
    };
  }, [unseen]);
  return { phase, speaker, run };
}
