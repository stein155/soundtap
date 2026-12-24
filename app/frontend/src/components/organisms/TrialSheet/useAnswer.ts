// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState } from 'react';
import {
  alreadyAnswered,
  codeOf,
  readTrial,
  shownTrial,
  trialKept,
  trialLeft,
} from '../../../hooks/trials';
import type { Notify } from '../../../hooks/useErrorReporter';
import { endTrial, keepTrial, playTrialSound } from '../../../lib/api';
import { failureText, statusOf } from '../../../lib/failure';
import { useI18n, type I18nKey, type TranslateFn } from '../../../lib/i18n';

type Asked = 'sound' | 'works' | 'back';

interface Failure {
  readonly speaker: string;
  readonly text: string;
  // Nobody held a key on the speaker: on a model whose keys were never tested they may do nothing.
  readonly unpressed: boolean;
}

const FAILED: Record<Asked, I18nKey> = {
  sound: 'trialSoundFailed',
  works: 'trialFailed',
  back: 'trialBackFailed',
};

// What a failed answer says. A test sound that never played is an answer in itself, and one the
// speaker keeps quiet about only needs its volume; a keep it could not finish is saved, and its
// next start does the rest.
function said(asked: Asked, err: unknown, t: TranslateFn): string {
  const code = codeOf(err);
  if (asked === 'sound' && code === 'precondition_failed') return t('trialSoundMuted');
  if (asked === 'sound' && code === 'unavailable') return t('trialSoundNone');
  if (asked === 'works' && statusOf(err) === 500) return t('trialSaved');
  return failureText(err, t(FAILED[asked]), t);
}

export interface Answer {
  // What is being asked of the speaker now; going back waits for a key held on it.
  readonly busy: Asked | null;
  readonly failure: Failure | null;
  readonly sound: () => void;
  readonly works: () => void;
  readonly back: () => void;
}

// What the owner answers about a speaker on trial. It outlives the sheet: going back waits up to
// a minute for a key on the speaker, and a sheet closed meanwhile says in a toast that it failed.
export function useAnswer(speaker: string, name: string, notify: Notify): Answer {
  const { t } = useI18n();
  const [asking, setAsking] = useState<{ speaker: string; asked: Asked } | null>(null);
  const [failure, setFailure] = useState<Failure | null>(null);

  const ask = async (asked: Asked, send: (to: string) => Promise<unknown>, done: () => void) => {
    setAsking({ speaker, asked });
    setFailure(null);
    try {
      await send(speaker);
      done();
    } catch (err) {
      // Answered on another phone, or over: the speaker's own word closes the question.
      if (alreadyAnswered(err) && (await readTrial(speaker)) === false) return;
      const text = said(asked, err, t);
      if (shownTrial()?.speaker === speaker)
        setFailure({ speaker, text, unpressed: codeOf(err) === 'not_confirmed' });
      else notify(text);
    } finally {
      setAsking(null);
    }
  };

  return {
    busy: asking?.speaker === speaker ? asking.asked : null,
    failure: failure?.speaker === speaker ? failure : null,
    sound: () => {
      void ask('sound', playTrialSound, () => undefined);
    },
    works: () => {
      void ask('works', keepTrial, () => {
        trialKept(speaker);
        notify(t('trialKept', { name }));
      });
    },
    back: () => {
      void ask('back', endTrial, () => trialLeft(speaker, name));
    },
  };
}
