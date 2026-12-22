// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Slider } from '../../../atoms/Slider';
import { Hint } from '../../../atoms/Hint';
import { useI18n } from '../../../../lib/i18n';
import { failureText } from '../../../../lib/failure';
import { setLipSync } from '../../../../lib/api/settings';
import { Card, Head, Level, Name, Scale } from './parts';
import { useTrailingSend } from './useTrailingSend';

// How long the soundbar's sound waits for the TV picture. Sent shortly after the
// last move, like the tone levels; 0 until the bar has said.
export function SoundbarLipSync({
  speaker,
  initial,
}: {
  readonly speaker?: string | undefined;
  // What the bar said, read with the rest of the page (useSoundReads); null without one.
  readonly initial: { ms: number | null; max: number } | null;
}): ReactElement | null {
  const { t } = useI18n();
  const [delay, setOwn] = useState(initial);
  const [error, setError] = useState('');
  const later = useTrailingSend(300);
  if (!delay) return null;
  const ms = delay.ms ?? 0;
  const change = (next: number) => {
    setOwn({ ...delay, ms: next });
    later(() => {
      setError('');
      setLipSync(next, speaker).catch((e: unknown) => setError(failureText(e, t('saveFailed'), t)));
    });
  };
  return (
    <Card>
      <Head>
        <Name>{t('lipSync')}</Name>
        <Level changed={ms !== 0}>{ms} ms</Level>
      </Head>
      <Slider
        tall
        value={ms}
        onChange={change}
        label={t('lipSync')}
        min={0}
        max={delay.max}
        step={10}
        origin={0}
        valueText={`${ms} ms`}
      />
      <Scale low="0 ms" high={`${delay.max} ms`} />
      {error !== '' && <Hint error>{error}</Hint>}
    </Card>
  );
}
