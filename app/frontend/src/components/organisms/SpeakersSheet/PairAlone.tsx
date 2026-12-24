// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { getChannel, type Channel } from '../../../lib/api/multiroom';
import { speakerArg, type Room } from '../../../hooks/useRooms';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, inheritFont, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  // Under the speaker's name, past its drawing.
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    minHeight: 44,
    paddingLeft: 78,
    paddingRight: 16,
    paddingBottom: 8,
    cursor: 'pointer',
  },
  pressed: { opacity: 0.7 },
  text: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  plays: { ...inheritFont, ...weight(600), fontSize: 13, lineHeight: 18, color: color.ink },
  gone: { ...inheritFont, fontSize: 12, lineHeight: 18, color: color.ink3 },
});

// Half of a stereo pair whose partner is gone plays one channel on its own: said at the
// speaker itself. A press opens its Stereo pair page, which unpairs it.
export function PairAlone({
  room,
  paired,
  onOpen,
}: {
  readonly room: Room;
  // The partner is there: nothing to say.
  readonly paired: boolean;
  readonly onOpen: () => void;
}): ReactElement | null {
  const { t } = useI18n();
  const speaker = speakerArg(room);
  const [channel, setOwn] = useState<Channel | null>(null);
  const ask = !paired && room.online;
  useEffect(() => {
    if (!ask) return undefined;
    let current = true;
    void getChannel(speaker).then((c) => current && setOwn(c));
    return () => {
      current = false;
    };
  }, [speaker, ask]);
  if (!ask || (channel !== 'left' && channel !== 'right')) return null;
  const side = channel === 'left' ? t('stereo_left') : t('stereo_right');
  return (
    <Tap onPress={onOpen} style={s.row} pressedStyle={s.pressed}>
      <View style={s.text}>
        <Text style={s.plays}>{t('stereoPairOnly', { side })}</Text>
        <Text style={s.gone}>{t('stereoPairGone')}</Text>
      </View>
      <Icon.chevron
        width={18}
        height={18}
        aria-hidden="true"
        style={{ display: 'block', color: color.ink3 }}
      />
    </Tap>
  );
}
