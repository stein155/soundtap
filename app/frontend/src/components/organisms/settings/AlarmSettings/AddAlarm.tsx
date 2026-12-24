// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { SubPage } from '../../../molecules/Accordion';
import { NEW_ALARM } from '../../../../lib/alarms';
import { useI18n } from '../../../../lib/i18n';
import type { WakeAlarm } from '../../../../lib/types';
import { LoudStep, STEPS, WhenStep, type StepProps } from './steps';
import type { Place } from './place';
import { useRun } from '../../../../hooks/useRun';
import { WhatStep } from './WhatStep';

const PAGES = [WhenStep, WhatStep, LoudStep] as const;

// A new alarm, one question a page: when, what, how loud. Back is the question before.
export function AddAlarm({
  onAdd,
  onBack,
  ...place
}: Place & {
  readonly onAdd: (alarm: WakeAlarm) => Promise<void>;
  readonly onBack: () => void;
}): ReactElement {
  const { t } = useI18n();
  const { busy, error, run } = useRun();
  const [step, setStep] = useState(1);
  const [alarm, setAlarm] = useState<WakeAlarm>(() => {
    const slot = place.presets.findIndex(Boolean) + 1;
    return slot > 0 ? { ...NEW_ALARM, slot } : NEW_ALARM;
  });
  const last = step === STEPS;
  const props: StepProps = {
    ...place,
    alarm,
    onChange: setAlarm,
    step,
    error,
    busy,
    done: last ? t('save') : t('setupNext'),
    onDone: () => {
      if (last) run(async () => onAdd(alarm), onBack);
      else setStep(step + 1);
    },
  };
  const Page = PAGES[step - 1] ?? WhenStep;
  return (
    <SubPage open onBack={() => (step === 1 ? onBack() : setStep(step - 1))} title={t('alarmAdd')}>
      <Page {...props} />
    </SubPage>
  );
}
