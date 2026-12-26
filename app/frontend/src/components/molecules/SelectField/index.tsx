// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import {
  asDiv,
  asInlineFlex,
  color,
  contrastEdge,
  currentColour,
  noAppearance,
  noOutline,
  radiusSm,
  weight,
} from '../../../ui/tokens';
import { Picker } from './Picker';
import type { PickerProps } from './types';

const s = StyleSheet.create({
  wrap: { ...asDiv, position: 'relative' },
  field: {
    ...noOutline,
    ...noAppearance,
    width: '100%',
    minHeight: 48,
    paddingVertical: 0,
    paddingRight: 40,
    paddingLeft: 12,
    borderWidth: 0,
    borderRadius: radiusSm,
    backgroundColor: color.surface2,
    color: color.ink,
    // No iOS focus zoom.
    fontSize: 16,
    ...weight(400),
    // As a text field: grey without an edge at rest, the ink ring only on focus.
    boxShadow: `inset 0 0 0 0 ${color.ink}`,
    cursor: 'pointer',
  },
  roomy: { paddingRight: 96 },
  // Edged as well for high contrast, which drops the shadow (tokens).
  focused: { boxShadow: `inset 0 0 0 2px ${color.ink}`, ...contrastEdge(2) },
  trail: {
    ...asInlineFlex,
    position: 'absolute',
    top: '50%',
    right: 42,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    ...currentColour(color.ink3),
    pointerEvents: 'none',
    transform: [{ translateY: '-50%' }],
  },
  chevron: {
    ...asDiv,
    position: 'absolute',
    top: '50%',
    right: 12,
    pointerEvents: 'none',
    transform: [{ translateY: '-50%' }, { rotate: '90deg' }],
  },
});

// A full-width select in the design's field style: the browser's own on the web,
// Picker.native.tsx in the app.
export function SelectField<V extends string>({
  trail,
  ...props
}: PickerProps<V> & {
  // What an option cannot show about the chosen one: Wi-Fi's lock and signal.
  readonly trail?: ReactNode;
}): ReactElement {
  const trailed = Boolean(trail);
  return (
    <View style={s.wrap}>
      <Picker {...props} style={[s.field, trailed && s.roomy]} focusedStyle={s.focused} />
      {trailed && <View style={s.trail}>{trail}</View>}
      <View style={s.chevron}>
        <Icon.chevron width={18} height={18} style={{ display: 'block', color: color.ink3 }} />
      </View>
    </View>
  );
}
