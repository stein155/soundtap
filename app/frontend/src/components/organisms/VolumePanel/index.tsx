// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Grip } from '../../atoms/Grip';
import { Icon } from '../../atoms/Icon';
import { SheetModal } from '../../molecules/SheetModal';
import { CardVolumes } from '../SpeakerCard/CardVolumes';
import { useI18n } from '../../../lib/i18n';
import type { Room } from '../../../hooks/useRooms';
import type { useRoomVolume } from '../../../hooks/useRoomVolume';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, fade, inheritFont, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  top: {
    ...asDiv,
    position: 'relative',
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    height: 52,
    borderBottomWidth: 1,
    borderStyle: 'solid',
    borderColor: color.border,
  },
  title: { ...inheritFont, ...weight(700), fontSize: 15, letterSpacing: 0.5, color: color.ink },
  close: {
    ...fade,
    position: 'absolute',
    right: 6,
    top: 4,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    cursor: 'pointer',
  },
  dim: { opacity: 0.6 },
});

const closeGlyph = {
  width: 22,
  height: 22,
  style: { display: 'block', color: color.ink },
} as const;

interface Props {
  readonly open: boolean;
  readonly onClose: () => void;
  // The name above the sliders: the speaker's, or its group's.
  readonly name: string;
  // The speaker first, then the ones playing along with it.
  readonly group: Room[];
  readonly volume: ReturnType<typeof useRoomVolume>;
  readonly onMute: (room: Room) => void;
}

// Volume without leaving the page, as Stockholm's panel behind the speaker bar's volume icon:
// a sheet from the bottom with its grip, the name and an X, then the sliders.
export function VolumePanel({ open, onClose, name, group, volume, onMute }: Props): ReactElement {
  const { t } = useI18n();
  return (
    <SheetModal open={open} onClose={onClose} label={`${t('volume')} ${name}`} frame="volume">
      {(close) => (
        <>
          <Grip />
          <View style={s.top}>
            <Text role="heading" aria-level={2} style={s.title}>
              {name}
            </Text>
            <Tap label={t('close')} onPress={close} style={s.close} pressedStyle={s.dim}>
              <Icon.close {...closeGlyph} />
            </Tap>
          </View>
          <CardVolumes group={group} volume={volume} onMute={onMute} />
        </>
      )}
    </SheetModal>
  );
}
