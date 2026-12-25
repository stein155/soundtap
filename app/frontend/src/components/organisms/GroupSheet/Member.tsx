// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { VolumeSlider } from '../../molecules/VolumeSlider';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { wrapNormal } from '../../../ui/tokens';
import { sp } from '../SpeakersSheet/look';

// The line under the name says what to do at times ("switch on to play there"): it wraps,
// where the speakers sheet cuts its now-playing line off.
const s = StyleSheet.create({ note: wrapNormal });

// One device that can play along, a speaker or another device: its picture, its name with
// a line on its state under it, and a switch; once it plays along, its own volume under it
// (with a mute button when onMute is given). What else it offers goes under that.
export function Member({
  picture,
  name,
  note,
  member,
  first,
  onToggle,
  volume,
  onVolume,
  onMute,
  muted,
  children,
}: {
  readonly picture: ReactNode;
  readonly name: string;
  readonly note?: string | undefined;
  readonly member: boolean;
  readonly first: boolean;
  readonly onToggle: () => void;
  // Without onVolume, no volume: a device that is not there has none to set.
  readonly volume: number;
  readonly onVolume?: ((v: number) => void) | undefined;
  readonly onMute?: (() => void) | undefined;
  readonly muted?: boolean | undefined;
  readonly children?: ReactNode;
}): ReactElement {
  const { t } = useI18n();
  return (
    <View style={[sp.member, !first && sp.between]}>
      <Tap role="switch" checked={member} onPress={onToggle} style={[sp.row, sp.memberRow]}>
        {picture}
        {note === undefined ? (
          <Text style={sp.memberName}>{name}</Text>
        ) : (
          <View style={sp.text}>
            <Text style={sp.name}>{name}</Text>
            <Text style={[sp.nowText, s.note]}>{note}</Text>
          </View>
        )}
        <View aria-hidden style={[sp.switch, member && sp.switchOn]}>
          <View style={[sp.knob, member && sp.knobOn]} />
        </View>
      </Tap>
      {member && onVolume && (
        <View style={sp.vol}>
          <VolumeSlider
            look="member"
            label={t('volumeOf', { name })}
            value={volume}
            onChange={onVolume}
            onMute={onMute}
            muted={muted}
            showValue
          />
        </View>
      )}
      {children}
    </View>
  );
}
