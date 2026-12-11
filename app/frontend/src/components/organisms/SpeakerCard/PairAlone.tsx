// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useI18n } from '../../../lib/i18n';
import { getChannel, setChannel, type Channel } from '../../../lib/api/multiroom';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import { paragraph } from '../../../ui/roles';
import { Tap } from '../../../ui/Tap';
import { asDiv, asTextBlock, color, fade, inheritFont, radius, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  grp: {
    ...asDiv,
    paddingTop: 22,
    paddingHorizontal: 18,
    paddingBottom: 24,
    borderTopWidth: 1,
    borderStyle: 'solid',
    borderColor: color.surface3,
    backgroundColor: color.surface2,
  },
  members: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 14,
    marginHorizontal: 18,
    textAlign: 'center',
    fontSize: 15,
    letterSpacing: 0,
    color: color.ink3,
  },
  pill: {
    ...asDiv,
    ...fade,
    width: '100%',
    height: 40,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radius,
    backgroundColor: color.accent,
    cursor: 'pointer',
  },
  pressed: { opacity: 0.7 },
  pillText: {
    ...inheritFont,
    ...weight(700),
    fontSize: 12,
    letterSpacing: 1,
    textTransform: 'uppercase',
    color: color.onAccent,
  },
});

// Half of a stereo pair whose partner is gone plays one channel on its own. The card says
// so and offers both channels back, without a trip to settings.
export function PairAlone({
  room,
  grouped,
}: {
  readonly room: Room;
  readonly grouped: boolean;
}): ReactElement | null {
  const { t } = useI18n();
  const speaker = speakerArg(room);
  const [channel, setOwn] = useState<Channel | null>(null);
  // While the speaker is being told, the button waits; a refusal says so on the card.
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (grouped || !room.online) return undefined;
    let current = true;
    void getChannel(speaker).then((c) => current && setOwn(c));
    return () => {
      current = false;
    };
  }, [speaker, grouped, room.online]);
  if (grouped || (channel !== 'left' && channel !== 'right')) return null;
  const side = channel === 'left' ? t('stereo_left') : t('stereo_right');
  const unpair = async () => {
    setBusy(true);
    setFailed(false);
    try {
      await setChannel('stereo', speaker);
      setOwn('stereo');
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <View style={s.grp}>
      <Text {...paragraph} style={s.members}>
        {t('stereoPairAlone', { side })}
      </Text>
      {failed && (
        <Text {...paragraph} role="alert" style={s.members}>
          {t('actionFailed', { name: room.name })}
        </Text>
      )}
      <Tap
        disabled={busy}
        onPress={() => {
          void unpair();
        }}
        style={s.pill}
        pressedStyle={s.pressed}
      >
        <Text style={s.pillText}>{t('stereoPairEnd')}</Text>
      </Tap>
    </View>
  );
}
