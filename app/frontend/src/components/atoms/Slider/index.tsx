// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { asDiv, color, contrastEdge, easeTransform, panY } from '../../../ui/tokens';
import { isTV } from '../../../ui/tv';
import { Stepper } from '../Stepper';
import { useSliderPointer } from './useSliderPointer';

interface Props {
  readonly value: number;
  readonly onChange: (value: number) => void;
  readonly label: string;
  readonly min?: number;
  readonly max?: number;
  // Where the fill starts. A volume fills from the left; bass fills from the speaker's
  // neutral value, which on a SoundTouch is the top of its range (-9..0).
  readonly origin?: number;
  // Arrow-key step.
  readonly step?: number;
  // How a screen reader says the value ("+3" rather than "3"), when it is not the number.
  readonly valueText?: string;
  // The slightly taller track of a settings card.
  readonly tall?: boolean;
}

const s = StyleSheet.create({
  track: {
    ...asDiv,
    position: 'relative',
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    flexDirection: 'row',
    alignItems: 'center',
    height: 24,
    // flexBasis 0% shares a row; in a column it would fold the track to nothing, with the knob
    // over the label above.
    minHeight: 24,
    cursor: 'pointer',
    ...panY,
  },
  tall: { height: 22, minHeight: 22 },
  withKeys: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 8, flexGrow: 1 },
  bar: {
    position: 'absolute',
    top: '50%',
    height: 4,
    borderRadius: 2,
    transform: [{ translateY: '-50%' }],
  },
  // Each part edged (tokens): in high contrast the rail is an outline, the level a solid line
  // and the knob a ring.
  rail: { left: 0, right: 0, ...contrastEdge(1), backgroundColor: color.rail },
  fill: { ...contrastEdge(2), backgroundColor: color.accentFill },
  originMark: {
    position: 'absolute',
    top: '50%',
    width: 2,
    height: 14,
    borderRadius: 999,
    ...contrastEdge(1),
    backgroundColor: color.borderStrong,
    transform: [{ translateX: '-50%' }, { translateY: '-50%' }],
  },
  thumb: {
    position: 'absolute',
    top: '50%',
    width: 22,
    height: 22,
    borderRadius: 999,
    ...contrastEdge(1),
    backgroundColor: color.thumb,
    boxShadow: `0 1px 3px rgba(0, 0, 0, 0.3), 0 0 0 1px ${color.borderStrong}`,
    transform: [{ translateX: '-50%' }, { translateY: '-50%' }],
    ...easeTransform,
  },
  held: { transform: [{ translateX: '-50%' }, { translateY: '-50%' }, { scale: 1.18 }] },
});

// The design's drag slider, as a real slider: a drag anywhere on the track
// (useSliderPointer), arrow keys, PageUp/PageDown and Home/End, and role="slider" for screen readers.
export function Slider({
  value,
  onChange,
  label,
  min = 0,
  max = 100,
  origin = min,
  step = 1,
  valueText,
  tall,
}: Props): ReactElement {
  const { active, props } = useSliderPointer({ value, min, max, step, onChange });
  const span = Math.max(1, max - min);
  const pct = ((value - min) / span) * 100;
  const originPct = ((origin - min) / span) * 100;
  const track = (
    <View
      {...props}
      role="slider"
      aria-label={label}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={value}
      aria-valuetext={valueText}
      style={[s.track, tall === true && s.tall]}
    >
      <View style={[s.bar, s.rail]} />
      {origin !== min && <View style={[s.originMark, { left: `${originPct}%` }]} />}
      <View
        style={[
          s.bar,
          s.fill,
          { left: `${Math.min(originPct, pct)}%`, width: `${Math.abs(pct - originPct)}%` },
        ]}
      />
      <View style={[s.thumb, active && s.held, { left: `${pct}%` }]} />
    </View>
  );
  if (!isTV()) return track;
  return (
    <View style={s.withKeys}>
      {track}
      <Stepper value={value} onChange={onChange} label={label} min={min} max={max} step={step} />
    </View>
  );
}
