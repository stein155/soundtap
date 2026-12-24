// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { View } from 'react-native';
import { SetMenu } from '../../molecules/SetMenu';
import { ListLoading } from '../../molecules/SheetLoading';
import { useRadioKeys } from '../../../hooks/useRadioKeys';
import type { SelectedRoom } from '../../../hooks/useSelectedRoom';
import { logoURL } from '../../../lib/artwork';
import { useI18n } from '../../../lib/i18n';
import { serviceName } from '../../../lib/playback';
import { PODCAST } from '../../../lib/podcastRef';
import { isScene } from '../../../lib/scenes';
import type { AlarmItem, Preset } from '../../../lib/types';
import { asDiv } from '../../../ui/tokens';
import { useFindItem } from '../SearchSheet/useFindItem';
import { ChoiceRow, type Choice } from '../settings/AlarmSettings/ChoiceRow';

// What a preset plays, for a scene to play it; null for a scene, and for what only the preset
// can start.
function presetItem(preset: Preset | null): AlarmItem | null {
  if (!preset || isScene(preset)) return null;
  const { name, logo: art, location, tuneInId } = preset;
  if (preset.source === 'SPOTIFY' || preset.source === PODCAST)
    return { source: preset.source, name, location, art };
  return tuneInId ? { source: 'TUNEIN', name, location: tuneInId, art } : null;
}

const same = (a: AlarmItem, b: AlarmItem | null): boolean =>
  a.source === b?.source && a.location === b.location;

// The presets, and what plays on none of them, each a choice that knows whether the scene
// plays it.
function useChoices(
  { speaker, live }: SelectedRoom,
  item: AlarmItem | null,
  onPick: (item: AlarmItem) => void
): {
  stored: Choice[];
  other: Choice[];
  chosen: number;
} {
  const { t } = useI18n();
  // What was found stays to choose again after a look at a preset.
  const [found, setFound] = useState(item);
  const items = live.presets.flatMap((preset, i) => {
    const plays = presetItem(preset);
    return plays ? [{ slot: i + 1, plays }] : [];
  });
  const onPreset = (one: AlarmItem) => items.some(({ plays }) => same(plays, one));
  if (item && item !== found && !onPreset(item)) setFound(item);
  // Of two presets with the same on them, the first.
  const chosen = items.findIndex(({ plays }) => same(plays, item));
  const choice = (key: string, plays: AlarmItem, sub: string, on: boolean): Choice => ({
    key,
    name: plays.name,
    sub,
    logo: logoURL(
      { logo: plays.art, tuneInId: plays.source === 'TUNEIN' ? plays.location : null },
      speaker
    ),
    on,
    pick: () => onPick(plays),
  });
  const other = found && !onPreset(found) ? [found] : [];
  return {
    stored: items.map(({ slot, plays }, i) =>
      choice(String(slot), plays, t('presetNumber', { slot }), i === chosen)
    ),
    other: other.map((one) => choice('found', one, serviceName(one.source, t), same(one, item))),
    chosen: chosen < 0 && other.some((one) => same(one, item)) ? items.length : chosen,
  };
}

// What a scene plays: what a preset does, or something found in TuneIn, in Spotify or among the
// podcasts.
export function WhatPick({
  selected,
  item,
  onPick,
}: {
  readonly selected: SelectedRoom;
  readonly item: AlarmItem | null;
  readonly onPick: (item: AlarmItem) => void;
}): ReactElement {
  const { speaker, live } = selected;
  const { t } = useI18n();
  const find = useFindItem(speaker, onPick);
  const { stored, other, chosen } = useChoices(selected, item, onPick);
  const all = [...stored, ...other];
  const keys = useRadioKeys(all.length, chosen, (i) => all[i]?.pick());
  const row = (choice: Choice) => (
    <ChoiceRow key={choice.key} choice={choice} index={all.indexOf(choice)} keys={keys} />
  );
  return (
    <>
      <View role="radiogroup" aria-label={t('sceneWhat')} style={asDiv}>
        {live.loading && (
          <SetMenu title={t('yourStations')}>
            <ListLoading rows={6} bleed={false} />
          </SetMenu>
        )}
        {!live.loading && stored.length > 0 && (
          <SetMenu title={t('yourStations')}>{stored.map(row)}</SetMenu>
        )}
        <SetMenu title={t('alarmElse')}>
          {other.map(row)}
          {find.rows}
        </SetMenu>
      </View>
      {find.page}
    </>
  );
}
