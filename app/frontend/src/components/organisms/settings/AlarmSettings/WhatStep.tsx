// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Art, artLook } from '../../../molecules/Art';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SheetModal } from '../../../molecules/SheetModal';
import { useRadioKeys, type RadioKeys } from '../../../../hooks/useRadioKeys';
import { alarmPreset } from '../../../../lib/alarms';
import { logoURL } from '../../../../lib/artwork';
import { useI18n } from '../../../../lib/i18n';
import { spotifyStatus, statusView } from '../../../../lib/spotify';
import type { AlarmItem, WakeAlarm } from '../../../../lib/types';
import { Tap } from '../../../../ui/Tap';
import { asDiv } from '../../../../ui/tokens';
import { StepPanel } from '../Mqtt/parts';
import { SearchPick, type Service } from '../../SearchSheet/SearchPick';
import { a } from './look';
import { StepEnd, useEyebrow, type StepProps } from './steps';

const SERVICE: Partial<Record<string, string>> = { SPOTIFY: 'Spotify', TUNEIN: 'TuneIn' };

interface Choice {
  key: string;
  name: string;
  sub: string;
  logo: string | null;
  on: boolean;
  pick: () => void;
}

function ChoiceRow({
  choice: { name, sub, logo, on, pick },
  index,
  keys,
}: {
  readonly choice: Choice;
  readonly index: number;
  readonly keys: RadioKeys;
}): ReactElement {
  return (
    <Tap
      role="radio"
      checked={on}
      tabIndex={keys.tabIndex(index)}
      onKeyDown={keys.onKeyDown}
      onPress={pick}
      style={a.choice}
      hoveredStyle={a.hovered}
    >
      <View aria-hidden style={[a.dot, on && a.dotOn]} />
      <Art src={logo} name={name} look={artLook.choice} />
      <View style={a.choiceText}>
        <Text numberOfLines={1} style={a.choiceName}>
          {name}
        </Text>
        <Text numberOfLines={1} style={a.choiceSub}>
          {sub}
        </Text>
      </View>
    </Tap>
  );
}

// Whether the speaker can play from Spotify itself: only then an alarm on it can.
function useSpotify(speaker: string): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => {
    let live = true;
    void spotifyStatus(speaker).then(
      (status) => live && setReady(['ready', 'connecting'].includes(statusView(status))),
      () => live && setReady(false)
    );
    return () => {
      live = false;
    };
  }, [speaker]);
  return ready;
}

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
            sub: `${t('alarmPreset')} ${i + 1}`,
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
    sub: SERVICE[item.source] ?? item.source,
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

// What: one of the presets, or something found in TuneIn or Spotify.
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
  // Whose page is open; it stays drawn while it closes.
  const [search, setSearch] = useState<Service>('tunein');
  const [open, setOpen] = useState(false);
  const find = (service: Service) => () => {
    setSearch(service);
    setOpen(true);
  };
  const spotify = useSpotify(speaker);
  const { stored, other, onFound } = useChoices({ alarm, onChange, presets, speaker });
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
          <SetItem icon="search" label="TuneIn" onPress={find('tunein')} />
          {spotify && <SetItem icon="search" label="Spotify" onPress={find('spotify')} />}
        </SetMenu>
      </View>
      <StepEnd {...end} disabled={chosen < 0} />
      <SheetModal open={open} onClose={() => setOpen(false)} label={t('alarmElse')} variant="page">
        {(close) => (
          <SearchPick
            service={search}
            speaker={speaker}
            onClose={close}
            onPick={(item) => {
              onFound(item);
              close();
            }}
          />
        )}
      </SheetModal>
    </>
  );
}
