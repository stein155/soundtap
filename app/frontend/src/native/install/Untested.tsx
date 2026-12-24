// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { ConfirmSheet } from '../../components/molecules/ConfirmSheet';
import type { StockSpeaker } from '../../lib/install/stock';
import type { InstallT } from './messages';

// What the owner should know about the model first: SoundTap has not run on it yet, or no model
// is known and it can be one of those. Null on a tested one.
export type UntestedNote = 'untestedNote' | 'untestedSome' | null;

export const noteOf = (known: StockSpeaker | null): UntestedNote => {
  if (known === null) return 'untestedSome';
  return known.untested === true ? 'untestedNote' : null;
};

// The question before the install on a model SoundTap has not run on yet (ADR 0146): what is not
// known, what the owner is asked afterwards, and that the speaker goes back by itself without an
// answer. An unknown model gets it too, with the untested ones named. ask() starts at once on a
// tested one. The app's wizard and Add speaker share it.
export function useUntestedConfirm(
  note: UntestedNote,
  t: InstallT,
  start: () => void
): { ask: () => void; sheet: ReactElement } {
  const [asking, setAsking] = useState(false);
  return {
    ask: () => {
      if (note === null) start();
      else setAsking(true);
    },
    sheet: (
      <ConfirmSheet
        open={asking}
        title={t(note ?? 'untestedNote')}
        body={t(note === 'untestedSome' ? 'untestedModels' : 'untestedText')}
        confirmLabel={t('untestedStart')}
        onConfirm={start}
        onClose={() => setAsking(false)}
      />
    ),
  };
}

// Whom the wizard installs on, what it says first about that model, and the start. A speaker the
// search did not find (seen is empty) tells its model once it is in setup mode; only one
// SoundTap has not run on yet, or no model at all, changes what the wizard says.
export function useSubject(
  seen: StockSpeaker | null,
  told: StockSpeaker | null,
  t: InstallT,
  run: (speaker: StockSpeaker | null) => void
): {
  speaker: StockSpeaker | null;
  note: UntestedNote;
  go: () => void;
  ask: () => void;
  sheet: ReactElement;
} {
  const known = seen ?? told;
  const note = noteOf(known);
  const speaker = known?.untested === true ? known : seen;
  const go = () => run(speaker);
  return { speaker, note, go, ...useUntestedConfirm(note, t, go) };
}
