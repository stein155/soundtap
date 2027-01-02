// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { TextButton } from '../../../atoms/TextButton';
import { SetItem } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { hasKey, setupOf, type HouseholdSpotify } from '../../../../hooks/useHouseholdSpotify';
import type { Room } from '../../../../hooks/useRooms';
import { useI18n, type TranslateFn } from '../../../../lib/i18n';
import { asDiv, color, gutter, inheritFont } from '../../../../ui/tokens';
import { SpeakerRow, failedBecause, said } from './parts';

const s = StyleSheet.create({
  player: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 52,
    paddingHorizontal: gutter,
  },
  label: { ...inheritFont, flexGrow: 1, fontSize: 15, color: color.ink },
  meta: { ...inheritFont, fontSize: 13, color: color.ink3 },
});

// How Spotify's player is on the speakers: up to date, a new one on its way, or stuck on an
// old one (the 90 days have passed and Spotify has no newer one, or it cannot be fetched).
function updates(hh: HouseholdSpotify, set: Room[], t: TranslateFn): string {
  const setups = set.map((r) => setupOf(hh.setups[r.id])).filter((x) => x !== null);
  const stuck = setups.find((x) => x.state === 'failed' && x.reason !== 'refused');
  if (stuck) return failedBecause(stuck, t);
  if (setups.some((x) => x.state === 'downloading' || (x.total ?? 0) > 0))
    return t('soloistUpdating');
  return t('soloistUpToDate');
}

// Spotify once it is set up: the speakers it is on and whether each was chosen in a Spotify
// app, the key for all of them, and the player's updates.
export function Manage({
  hh,
  onAdd,
  onLink,
  onReplace,
}: {
  readonly hh: HouseholdSpotify;
  readonly onAdd: () => void;
  readonly onLink: () => void;
  readonly onReplace: () => void;
}): ReactElement {
  const { t } = useI18n();
  const set = hh.rooms.filter((r) => hasKey(hh.setups[r.id]));
  const more = hh.rooms.some((r) => r.online && setupOf(hh.setups[r.id])?.state === 'noKey');
  return (
    <>
      <SetMenu
        title={t('speakers')}
        action={more ? <TextButton onPress={onAdd}>{t('soloistAdd')}</TextButton> : undefined}
      >
        {set.map((room) => {
          const setup = setupOf(hh.setups[room.id]);
          const line =
            setup?.state === 'ready'
              ? { text: t('soloistNotChosen'), tone: 'plain' as const }
              : said(setup, 'pair', t);
          return (
            <SpeakerRow
              key={room.id}
              room={room}
              line={line}
              end={
                setup?.state === 'ready' ? (
                  <TextButton onPress={onLink}>{t('soloistLink')}</TextButton>
                ) : undefined
              }
            />
          );
        })}
      </SetMenu>
      <SetMenu title={t('soloistKey')} note={t('soloistReplaceKeyDesc')}>
        <SetItem label={t('soloistReplaceKey')} onPress={onReplace} />
      </SetMenu>
      <SetMenu title={t('soloistUpdates')} note={t('soloistUpdatesNote')}>
        <View style={s.player}>
          <Text style={s.label}>{t('soloistPlayer')}</Text>
          <Text role="status" style={s.meta}>
            {updates(hh, set, t)}
          </Text>
        </View>
      </SetMenu>
    </>
  );
}
