// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { ConfirmSheet } from '../../components/molecules/ConfirmSheet';
import type { StockSpeaker } from '../../lib/install/stock';
import type { InstallKey, InstallT } from './messages';

// The question before the install on a model SoundTap has not run on yet (ADR 0144): what is not
// known, what the owner is asked afterwards, and that the speaker goes back by itself without an
// answer. ask() starts at once on every other model. The app's wizard and Add speaker share it.
export function useUntestedConfirm(
  untested: boolean,
  t: InstallT,
  start: () => void
): { ask: () => void; sheet: ReactElement } {
  const [asking, setAsking] = useState(false);
  return {
    ask: () => {
      if (untested) setAsking(true);
      else start();
    },
    sheet: (
      <ConfirmSheet
        open={asking}
        title={t('untestedNote')}
        body={t('untestedText')}
        confirmLabel={t('untestedStart')}
        onConfirm={start}
        onClose={() => setAsking(false)}
      />
    ),
  };
}

const noteOf = (known: StockSpeaker | null): InstallKey | null => {
  if (known === null) return 'untestedModels';
  return known.untested === true ? 'untestedNote' : null;
};

// Whom the wizard installs on, what it says first about that model, and the start. A speaker the
// search did not find (seen is empty) tells its model once it is in setup mode; only one
// SoundTap has not run on yet changes what the wizard says. With no model at all the note names
// the untested ones.
export function useSubject(
  seen: StockSpeaker | null,
  told: StockSpeaker | null,
  t: InstallT,
  run: (speaker: StockSpeaker | null) => void
): {
  speaker: StockSpeaker | null;
  note: InstallKey | null;
  go: () => void;
  ask: () => void;
  sheet: ReactElement;
} {
  const untested = (seen ?? told)?.untested === true;
  const speaker = untested ? (seen ?? told) : seen;
  const go = () => run(speaker);
  return { speaker, note: noteOf(seen ?? told), go, ...useUntestedConfirm(untested, t, go) };
}
