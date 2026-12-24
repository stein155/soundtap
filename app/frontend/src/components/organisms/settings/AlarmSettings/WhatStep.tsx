// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { View } from 'react-native';
import { SetMenu } from '../../../molecules/SetMenu';
import { useRadioKeys } from '../../../../hooks/useRadioKeys';
import { alarmPreset } from '../../../../lib/alarms';
import { logoURL } from '../../../../lib/artwork';
import { useI18n } from '../../../../lib/i18n';
import { serviceName } from '../../../../lib/playback';
import type { AlarmItem, WakeAlarm } from '../../../../lib/types';
import { asDiv } from '../../../../ui/tokens';
import { StepPanel } from '../Mqtt/parts';
import { useFindItem } from '../../SearchSheet/useFindItem';
import { ChoiceRow, type Choice } from './ChoiceRow';
import { StepEnd, useEyebrow, type StepProps } from './steps';

// An alarm that plays a preset, and one that plays something on no preset.
const onPreset = ({ item: _, ...alarm }: WakeAlarm, slot: number): WakeAlarm => ({
  ...alarm,
  slot,
});
const onItem = ({ slot: _, ...alarm }: WakeAlarm, item: AlarmItem): WakeAlarm => ({
  ...alarm,
  item,
});

// The presets and what was found, each a choice that knows whether the alarm plays it.
function useChoices({
  alarm,
  onChange,
  presets,
  speaker,
}: Pick<StepProps, 'alarm' | 'onChange' | 'presets' | 'speaker'>): {
  stored: Choice[];
  other: Choice[];
  onFound: (item: AlarmItem) => void;
} {
  const { t } = useI18n();
  // What was found stays to choose again after a look at a preset.
  const [found, setFound] = useState(alarm.item);
  const plays = alarm.item ? null : alarmPreset(alarm, presets);
  const stored = presets.flatMap((preset, i): Choice[] =>
    preset
      ? [
          {
            key: String(i + 1),
            name: preset.name,
            sub: t('presetNumber', { slot: i + 1 }),
            logo: logoURL(preset, speaker),
            on: preset === plays,
            pick: () => onChange(onPreset(alarm, i + 1)),
          },
        ]
      : []
  );
  const fromFound = (item: AlarmItem): Choice => ({
    key: 'found',
    name: item.name,
    sub: serviceName(item.source, t),
    logo: logoURL(
      { logo: item.art, tuneInId: item.source === 'TUNEIN' ? item.location : null },
      speaker
    ),
    on: alarm.item !== undefined,
    pick: () => onChange(onItem(alarm, item)),
  });
  return {
    stored,
    other: found ? [fromFound(found)] : [],
    onFound: (item) => {
      setFound(item);
      onChange(onItem(alarm, item));
    },
  };
}

// What: one of the presets, something found in TuneIn or Spotify, or a podcast's newest
// episode not heard yet.
export function WhatStep({
  alarm,
  onChange,
  step,
  speaker,
  presets,
  name: _,
  ...end
}: StepProps): ReactElement {
  const { t } = useI18n();
  const { stored, other, onFound } = useChoices({ alarm, onChange, presets, speaker });
  const find = useFindItem(speaker, onFound);
  const all = [...stored, ...other];
  const chosen = all.findIndex((choice) => choice.on);
  const keys = useRadioKeys(all.length, chosen, (i) => all[i]?.pick());
  const row = (choice: Choice) => (
    <ChoiceRow key={choice.key} choice={choice} index={all.indexOf(choice)} keys={keys} />
  );
  return (
    <>
      <StepPanel eyebrow={useEyebrow(step)} title={t('alarmWhatTitle')} lead={t('alarmWhatLead')} />
      <View role="radiogroup" aria-label={t('alarmWhatTitle')} style={asDiv}>
        {stored.length > 0 && <SetMenu title={t('yourStations')}>{stored.map(row)}</SetMenu>}
        <SetMenu title={t('alarmElse')}>
          {other.map(row)}
          {find.rows}
        </SetMenu>
      </View>
      <StepEnd {...end} disabled={chosen < 0} />
      {find.page}
    </>
  );
}
