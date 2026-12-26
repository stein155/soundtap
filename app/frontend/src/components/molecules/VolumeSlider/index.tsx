// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { useRingColour } from '../../../ui/ring';
import { ring, Tap, usedKeyboard } from '../../../ui/Tap';
import { color, contrastEdge } from '../../../ui/tokens';
import { isTV } from '../../../ui/tv';
import { Stepper } from '../../atoms/Stepper';
import { partsFor, v, type VolumeLook } from './look';
import { coarse, useVolumePointer } from './pointer';

export type { VolumeLook } from './look';

interface Props {
  readonly value: number;
  readonly onChange: (volume: number) => void;
  readonly label: string;
  // Taps on the speaker icon; without it the icon is only a picture.
  readonly onMute?: (() => void) | undefined;
  // Whether the icon shows muted; without it, a level of 0 is muted.
  readonly muted?: boolean | undefined;
  // Drawn on a dark picture (now playing) instead of a card.
  readonly light?: boolean | undefined;
  // Where else it sits, when not on a card.
  readonly look?: VolumeLook | undefined;
  // The level as a number at the slider's end, as on now playing.
  readonly showValue?: boolean;
}

// The knob's edge for high contrast (tokens), as a plain style, not a class.
const thumbEdge = contrastEdge(1);

const glyph = (size: number, c: string) =>
  ({ width: size, height: size, style: { display: 'block', color: c } }) as const;

// The speaker icon at the slider's start, which mutes and unmutes.
function MuteIcon({
  look,
  muted,
  onMute,
}: {
  readonly look: VolumeLook;
  readonly muted: boolean;
  readonly onMute?: (() => void) | undefined;
}): ReactElement | null {
  const { t } = useI18n();
  if (look === 'member' && !onMute) return null;
  const ink = look === 'dark' ? '#fff' : color.ink;
  const size = look === 'dark' || look === 'all' ? 20 : 22;
  const icon = muted ? <Icon.mute {...glyph(size, ink)} /> : <Icon.volume {...glyph(size, ink)} />;
  const place = [
    v.ico,
    look === 'panel' && v.panelIco,
    (look === 'dark' || look === 'all') && v.edgeIco,
  ];
  if (!onMute)
    return (
      <View aria-hidden style={[place, v.still]}>
        {icon}
      </View>
    );
  return (
    <Tap label={t('mute')} pressed={muted} onPress={onMute} style={place}>
      {icon}
    </Tap>
  );
}

// A volume slider with the speaker icon at its start. A mouse sets the level on the bar;
// on a touch screen only the knob drags and a tap on the bar nudges it (pointer.ts).
export function VolumeSlider({
  value,
  onChange,
  label,
  onMute,
  muted,
  light = false,
  look: given,
  showValue = false,
}: Props): ReactElement {
  const look: VolumeLook = given ?? (light ? 'dark' : 'card');
  const parts = partsFor(look);
  const pointer = useVolumePointer(value, onChange);
  const [focused, setFocused] = useState(false);
  const ringColour = useRingColour();
  const pct = Math.max(0, Math.min(100, value));
  return (
    <View role="group" aria-label={label} style={parts.vol}>
      <MuteIcon look={look} muted={muted ?? value === 0} onMute={onMute} />
      <View {...pointer.track} testID="volume-track" style={[parts.track, coarse && v.tapTrack]}>
        <View style={parts.rail} />
        <View style={[parts.fill, { width: `${pct}%` }]} />
        <View
          {...pointer.thumb}
          role="slider"
          aria-label={label}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={value}
          aria-valuetext={String(value)}
          focusable={!isTV()}
          onFocus={() => setFocused(usedKeyboard())}
          onBlur={() => setFocused(false)}
          style={[
            parts.thumb,
            // Inline, not in look.ts: the page's rule that drops a ring after a click takes a
            // class's outline away, and a knob held with the mouse would vanish in high contrast.
            thumbEdge,
            pointer.dragging && v.held,
            { left: `${pct}%` },
            focused && ring,
            focused && ringColour !== undefined && { outlineColor: ringColour },
          ]}
        >
          {coarse && <View style={v.reach} />}
        </View>
      </View>
      {isTV() && <Stepper value={value} onChange={onChange} label={label} />}
      {showValue && (
        <Text aria-hidden style={parts.value}>
          {value}
        </Text>
      )}
    </View>
  );
}
