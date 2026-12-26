// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet, type StyleProp, type ViewStyle } from 'react-native';
import { asDiv, color, contrastEdge, easeTransform, inheritFont, weight } from '../../../ui/tokens';

// Where a volume slider sits: on a card, in the volume panel, over now playing's picture,
// or in the group sheet (a member's, under its name, and the whole group's).
export type VolumeLook = 'card' | 'panel' | 'dark' | 'member' | 'all';

export const v = StyleSheet.create({
  vol: { ...asDiv, flexDirection: 'row', alignItems: 'center', gap: 4 },
  tight: { gap: 0 },
  darkVol: { marginTop: 12 },
  memberVol: { marginTop: -12 },
  ico: {
    ...asDiv,
    flexShrink: 0,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    cursor: 'pointer',
  },
  still: { cursor: 'default' },
  panelIco: { marginLeft: -11 },
  edgeIco: { marginLeft: -12 },
  track: {
    ...asDiv,
    position: 'relative',
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    height: 44,
    touchAction: 'none',
    cursor: 'pointer',
  },
  // On a touch screen the bar leaves swipes to the page (pinch-zoom too); the knob keeps
  // its finger.
  tapTrack: { touchAction: 'manipulation' },
  panelTrack: { marginRight: 11 },
  bar: {
    position: 'absolute',
    left: 0,
    top: '50%',
    height: 4,
    marginTop: -2,
    borderRadius: 2,
  },
  // Edged for high contrast, as the plain Slider's parts are.
  rail: { right: 0, ...contrastEdge(1), backgroundColor: color.rail },
  darkRail: { backgroundColor: 'rgba(255, 255, 255, 0.3)' },
  fill: { ...contrastEdge(2), backgroundColor: color.switchOn },
  darkFill: { backgroundColor: '#fff' },
  thumb: {
    position: 'absolute',
    top: '50%',
    width: 22,
    height: 22,
    borderRadius: 999,
    backgroundColor: color.thumb,
    boxShadow: '0 1px 4px rgba(0, 0, 0, 0.35)',
    touchAction: 'none',
    transform: [{ translateX: '-50%' }, { translateY: '-50%' }],
    ...easeTransform,
  },
  small: { width: 20, height: 20 },
  darkThumb: { backgroundColor: '#fff' },
  held: { transform: [{ translateX: '-50%' }, { translateY: '-50%' }, { scale: 1.15 }] },
  // On a touch screen the knob's target reaches 44 px.
  reach: { position: 'absolute', top: -11, right: -11, bottom: -11, left: -11, borderRadius: 999 },
  value: {
    ...inheritFont,
    ...weight(600),
    minWidth: 28,
    textAlign: 'right',
    fontSize: 13,
    fontVariant: ['tabular-nums'],
    color: color.ink,
  },
  darkValue: { marginLeft: 12, color: '#fff' },
  memberValue: { minWidth: 24, marginLeft: 12, color: color.ink3 },
});

// The parts' styles for where the slider sits.
type Part = StyleProp<ViewStyle>;

export function partsFor(
  look: VolumeLook
): Record<'vol' | 'track' | 'rail' | 'fill' | 'thumb' | 'value', Part> {
  const dark = look === 'dark';
  const small = dark || look === 'member';
  return {
    vol: [
      v.vol,
      look !== 'card' && look !== 'panel' && v.tight,
      dark && v.darkVol,
      look === 'member' && v.memberVol,
    ],
    track: [v.track, look === 'panel' && v.panelTrack],
    rail: [v.bar, v.rail, dark && v.darkRail],
    fill: [v.bar, v.fill, dark && v.darkFill],
    thumb: [v.thumb, small && v.small, dark && v.darkThumb],
    value: [v.value, dark && v.darkValue, look === 'member' && v.memberValue],
  };
}
