// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { VolumeSlider } from '../../molecules/VolumeSlider';
import { useI18n } from '../../../lib/i18n';
import type { Room } from '../../../hooks/useRooms';
import type { useRoomVolume } from '../../../hooks/useRoomVolume';
import { paragraph } from '../../../ui/roles';
import { asDiv, asTextBlock, color, inheritFont, weight } from '../../../ui/tokens';

const average = (rooms: Room[]) =>
  Math.round(rooms.reduce((sum, r) => sum + r.volume, 0) / rooms.length);

const s = StyleSheet.create({
  vols: { ...asDiv, paddingTop: 20, paddingHorizontal: 16 },
  name: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 18,
    marginBottom: 4,
    textAlign: 'center',
    fontSize: 15,
    letterSpacing: -0.2,
    color: color.ink,
  },
  title: { ...weight(700), marginTop: 0 },
});

interface Props {
  // The speaker first, then the ones playing along with it.
  readonly group: Room[];
  readonly volume: ReturnType<typeof useRoomVolume>;
  readonly onMute: (room: Room) => void;
}

// One slider for a lone speaker; for a group, one for all of them and one per speaker.
export function CardVolumes({ group, volume, onMute }: Props): ReactElement {
  const { t } = useI18n();
  const [room] = group;
  if (room && group.length === 1) {
    return (
      <View style={s.vols}>
        <VolumeSlider
          look="panel"
          label={t('volume')}
          value={room.volume}
          onChange={(v) => volume.setRoomVolume(room, v)}
          onMute={() => onMute(room)}
        />
      </View>
    );
  }
  return (
    <View style={s.vols}>
      <Text {...paragraph} style={[s.name, s.title]}>
        {t('grpVolume')}
      </Text>
      <VolumeSlider
        look="panel"
        label={t('grpVolume')}
        value={average(group)}
        onChange={volume.setGroupVolume}
      />
      {group.map((member) => (
        <View key={member.id} style={asDiv}>
          <Text {...paragraph} style={s.name}>
            {member.name}
          </Text>
          <VolumeSlider
            look="panel"
            label={t('volumeOf', { name: member.name })}
            value={member.volume}
            onChange={(v) => volume.setRoomVolume(member, v)}
            onMute={() => onMute(member)}
          />
        </View>
      ))}
    </View>
  );
}
