// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { SubPage } from '../../../molecules/Accordion';
import { setupOf, type HouseholdSpotify } from '../../../../hooks/useHouseholdSpotify';
import type { Room } from '../../../../hooks/useRooms';
import { useI18n, type TranslateFn } from '../../../../lib/i18n';
import { arrived } from './parts';
import { BadKeyStep, DoneStep, InstallStep, PairStep } from './Progress';
import { KeyStep, PasteStep, SpeakersStep } from './Steps';

export type Step = 'key' | 'paste' | 'speakers' | 'install' | 'pair' | 'done' | 'badKey';

// "Step n of total" for a step; with one speaker to pick from the picking is left out.
function stepLabel(choosing: boolean, t: TranslateFn): (which: Step) => string {
  const numbers: Partial<Record<Step, number>> = {
    key: 1,
    paste: 2,
    speakers: 3,
    install: choosing ? 4 : 3,
    pair: choosing ? 5 : 4,
  };
  return (which) => t('setupStep', { n: numbers[which] ?? 0, total: choosing ? 5 : 4 });
}

// Hands the key to speakers, and keeps which it did not reach until they take it.
function useSending(hh: HouseholdSpotify, key: string) {
  const [unsent, setUnsent] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const send = async (to: Room[]) => {
    setBusy(true);
    const missed = await hh.install(key, to);
    setUnsent((was) => {
      const next = new Set([...was].filter((id) => !to.some((r) => r.id === id)));
      for (const r of missed) next.add(r.id);
      return next;
    });
    setBusy(false);
  };
  const again = (room: Room) => {
    void send([room]);
  };
  return { unsent, busy, send, again };
}

// How far the speakers the key went to are: installed, linked, or refused by Spotify.
function progress(hh: HouseholdSpotify, targets: Room[]) {
  const installed = targets.filter((r) => arrived(hh.setups[r.id], 'install'));
  return {
    refused: targets.some((r) => setupOf(hh.setups[r.id])?.reason === 'refused'),
    installed,
    linked: installed.filter((r) => arrived(hh.setups[r.id], 'pair')),
  };
}

// Where the speakers take the owner after the install: to the refused-key screen when Spotify
// refused the key at login on one of them, to the end once every installed one is linked.
function moved(step: Step, refused: boolean, installed: number, linked: number): Step {
  if ((step === 'install' || step === 'pair') && refused) return 'badKey';
  if (step === 'pair' && installed > 0 && linked === installed) return 'done';
  return step;
}

interface Props {
  readonly hh: HouseholdSpotify;
  // The speakers the set-up is for: all of them, those without Spotify yet (Add), or those
  // with it (Replace key), in the household's order.
  readonly candidates: Room[];
  readonly start: Step;
  readonly onClose: () => void;
}

// The step before another, for the back arrow: none before the step the set-up opened at.
function before(step: Step, start: Step): Step | undefined {
  const earlier: Partial<Record<Step, Step>> = { paste: 'key', speakers: 'paste' };
  return step === start ? undefined : earlier[step];
}

// The set-up: make a key, paste it, pick the speakers, install, and choose each speaker once
// in the Spotify app. With one speaker to pick from, the picking is left out.
export function Wizard({ hh, candidates, start, onClose }: Props): ReactElement {
  const { t } = useI18n();
  const [chosen, setStep] = useState<Step>(start);
  const [key, setKey] = useState('');
  const can = candidates.filter((r) => r.online && setupOf(hh.setups[r.id]) !== null);
  // The speakers the key went to.
  const [targets, setTargets] = useState<Room[]>(start === 'pair' ? can : []);
  const { unsent, busy, send, again } = useSending(hh, key);
  const eyebrow = stepLabel(candidates.length > 1, t);
  const install = (to: Room[]) => {
    setTargets(to);
    setStep('install');
    void send(to);
  };

  const { refused, installed, linked } = progress(hh, targets);
  const step = moved(chosen, refused, installed.length, linked.length);

  const back = () => {
    const to = before(step, start);
    if (to) setStep(to);
    else onClose();
  };
  const pages: Record<Step, () => ReactElement> = {
    key: () => <KeyStep eyebrow={eyebrow('key')} onNext={() => setStep('paste')} />,
    paste: () => (
      <PasteStep
        eyebrow={eyebrow('paste')}
        apiKey={key}
        onKey={setKey}
        canSend={can.length > 0}
        onNext={() => (candidates.length > 1 ? setStep('speakers') : install(can))}
      />
    ),
    speakers: () => (
      <SpeakersStep
        eyebrow={eyebrow('speakers')}
        hh={hh}
        candidates={candidates}
        can={can}
        onInstall={install}
      />
    ),
    install: () => (
      <InstallStep
        hh={hh}
        eyebrow={eyebrow('install')}
        targets={targets}
        unsent={unsent}
        busy={busy}
        onAgain={again}
        onNext={() => setStep('pair')}
      />
    ),
    pair: () => (
      <PairStep
        hh={hh}
        eyebrow={eyebrow('pair')}
        installed={installed}
        linked={linked}
        onClose={onClose}
      />
    ),
    done: () => <DoneStep linked={linked} onClose={onClose} />,
    badKey: () => (
      <BadKeyStep
        eyebrow={eyebrow('pair')}
        onNewKey={() => setStep('key')}
        onPasteAgain={() => {
          setKey('');
          setStep('paste');
        }}
      />
    ),
  };
  return (
    <SubPage open onBack={back} title={t('soloistSetUp')}>
      {pages[step]()}
    </SubPage>
  );
}
