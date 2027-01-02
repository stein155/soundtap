// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Hint } from '../../../atoms/Hint';
import { Note } from '../../../atoms/Note';
import { Frame } from '../../../molecules/SaveBar';
import { SetSwitch } from '../../../molecules/SetItem';
import { SetMenu } from '../../../molecules/SetMenu';
import { SettingsLoading } from '../../../molecules/SheetLoading';
import { useHouseholdPrefs } from '../../../../hooks/useHouseholdPrefs';
import { hasKey, setupOf, useHouseholdSpotify } from '../../../../hooks/useHouseholdSpotify';
import type { Room } from '../../../../hooks/useRooms';
import { useI18n } from '../../../../lib/i18n';
import { paragraph } from '../../../../ui/roles';
import { asDiv, color, inheritFont, leading, weight } from '../../../../ui/tokens';
import { Tile } from '../BluetoothSettings/parts';
import { Integration } from '../SettingsOverview';
import { Manage } from './Manage';
import { Wizard, type Step } from './Wizard';

const s = StyleSheet.create({
  intro: { ...asDiv, alignItems: 'center', paddingVertical: 24, paddingHorizontal: 16 },
  title: { ...inheritFont, marginTop: 14, fontSize: 17, ...weight(700), color: color.ink },
  desc: {
    ...inheritFont,
    maxWidth: 280,
    marginTop: 4,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    textAlign: 'center',
    color: color.ink3,
  },
});

// What is open over the page: the set-up, for which speakers and from which step.
interface Open {
  start: Step;
  candidates: Room[];
}

// Spotify through Spotify's own player, Soloist, on every speaker of the household. Before
// any speaker has a key the page says why a key is needed and offers the set-up; after, it
// manages the speakers, the key and the player's updates.
export function Spotify({ rooms }: { readonly rooms: Room[] }): ReactElement {
  const { t } = useI18n();
  const hh = useHouseholdSpotify(rooms);
  const [open, setOpen] = useState<Open | null>(null);
  const prefs = useHouseholdPrefs(rooms);
  // Not one speaker took the last change of the switch: it went back, and says why.
  const [failed, setFailed] = useState(false);
  if (open)
    return (
      <Wizard
        hh={hh}
        candidates={open.candidates}
        start={open.start}
        onClose={() => setOpen(null)}
      />
    );
  if (!hh.loaded) return <SettingsLoading groups={[3]} titled={false} />;

  // Only speakers with a SoundTap older than the set-up answered (an app talking to them):
  // the page stays what it was there, the switch alone.
  const answered = hh.rooms.filter(
    (r) => hh.setups[r.id] !== undefined && hh.setups[r.id] !== null
  );
  if (answered.length > 0 && answered.every((r) => setupOf(hh.setups[r.id]) === null))
    return <Integration rooms={rooms} which="spotify" />;

  const withKey = hh.rooms.filter((r) => hasKey(hh.setups[r.id]));
  const without = hh.rooms.filter((r) => !hasKey(hh.setups[r.id]));
  if (withKey.length === 0)
    return (
      <>
        <SetMenu>
          <View style={s.intro}>
            <Tile icon="spotify" size={56} />
            <Text role="heading" aria-level={2} style={s.title}>
              {t('soloistSetUp')}
            </Text>
            <Text {...paragraph} style={s.desc}>
              {t('soloistIntro')}
            </Text>
          </View>
        </SetMenu>
        <Note>{t('soloistIntroBefore')}</Note>
        <Frame>
          <Button
            wide
            variant="stockholm"
            onPress={() => setOpen({ start: 'key', candidates: hh.rooms })}
          >
            {t('soloistSetUp')}
          </Button>
        </Frame>
      </>
    );
  const on = prefs.integrations?.spotify;
  return (
    <>
      <Manage
        hh={hh}
        onAdd={() => setOpen({ start: 'paste', candidates: without })}
        onLink={() => setOpen({ start: 'pair', candidates: withKey })}
        onReplace={() => setOpen({ start: 'paste', candidates: withKey })}
      />
      {/* Spotify can still be switched off on every speaker without removing the key. */}
      {on !== undefined && (
        <SetMenu note={t('spotifyHint')}>
          <SetSwitch
            icon="spotify"
            label="Spotify"
            on={on}
            onToggle={() => {
              setFailed(false);
              void prefs.saveIntegration('spotify', !on).then((ok) => setFailed(!ok));
            }}
          />
          {failed && (
            <Hint error role="alert">
              {t('saveFailed')}
            </Hint>
          )}
        </SetMenu>
      )}
    </>
  );
}
