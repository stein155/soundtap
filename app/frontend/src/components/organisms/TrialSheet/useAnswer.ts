// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, useState } from 'react';
import {
  alreadyAnswered,
  codeOf,
  readTrial,
  shownTrial,
  trialKept,
  trialLeft,
  useShownTrial,
} from '../../../hooks/trials';
import type { Notify } from '../../../hooks/useErrorReporter';
import { endTrial, keepTrial, playTrialSound } from '../../../lib/api';
import { failureText, refused } from '../../../lib/failure';
import { useI18n, type I18nKey, type TranslateFn } from '../../../lib/i18n';

type Asked = 'sound' | 'works' | 'back';

interface Failure {
  readonly speaker: string;
  readonly text: string;
  // Going back did not work for want of a key held on the speaker, or of an answer: on a model
  // whose keys were never tested they may do nothing, and it goes back without them too.
  readonly alone: boolean;
}

const FAILED: Record<Asked, I18nKey> = {
  sound: 'trialSoundFailed',
  works: 'trialFailed',
  back: 'trialBackFailed',
};

// What a failed answer says. A test sound that never played is an answer in itself, and one the
// speaker keeps quiet about only needs its volume.
function said(asked: Asked, err: unknown, t: TranslateFn): string {
  const code = codeOf(err);
  if (asked === 'sound' && code === 'precondition_failed') return t('trialSoundMuted');
  if (asked === 'sound' && code === 'unavailable') return t('trialSoundNone');
  return failureText(err, t(FAILED[asked]), t);
}

// Whether waiting still leads back: not where the speaker itself said no to more than the key.
const goesAlone = (err: unknown): boolean =>
  codeOf(err) === 'not_confirmed' || (!refused(err) && codeOf(err) !== 'unsupported');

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
  // By speaker: one that waits for a key does not free the buttons of another.
  const [asking, setAsking] = useState<ReadonlyMap<string, Asked>>(new Map());
  // The same, known at once: a second tap comes before the buttons are drawn disabled.
  const running = useRef(new Set<string>());
  const [failure, setFailure] = useState<Failure | null>(null);
  // Closed, or another speaker's: opened again, the sheet starts without it.
  const open = useShownTrial()?.speaker;
  if (failure !== null && failure.speaker !== open) setFailure(null);

  const ask = async <T>(
    asked: Asked,
    send: (to: string) => Promise<T>,
    done: (said: T) => void
  ) => {
    if (running.current.has(speaker)) return;
    running.current.add(speaker);
    setAsking((now) => new Map(now).set(speaker, asked));
    setFailure(null);
    try {
      done(await send(speaker));
    } catch (err) {
      // Answered on another phone, or over: the speaker's own word closes the question.
      if (alreadyAnswered(err) && (await readTrial(speaker)) === false) return;
      const text = said(asked, err, t);
      if (shownTrial()?.speaker === speaker)
        setFailure({
          speaker,
          text,
          alone: asked === 'back' && goesAlone(err),
        });
      else notify(text);
    } finally {
      running.current.delete(speaker);
      setAsking((now) => {
        const next = new Map(now);
        next.delete(speaker);
        return next;
      });
    }
  };

  return {
    busy: asking.get(speaker) ?? null,
    failure: failure?.speaker === speaker ? failure : null,
    sound: () => {
      void ask('sound', playTrialSound, () => undefined);
    },
    works: () => {
      void ask('works', keepTrial, (confirmed) => {
        trialKept(speaker);
        notify(t(confirmed ? 'trialKept' : 'trialSaved', { name }));
      });
    },
    back: () => {
      void ask('back', endTrial, () => trialLeft(speaker, name));
    },
  };
}
