// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Checkbox } from '../../atoms/Checkbox';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, inheritFont, weight } from '../../../ui/tokens';

interface Props {
  readonly on: boolean;
  readonly title: string;
  readonly disabled?: boolean;
  readonly onToggle: () => void;
}

const s = StyleSheet.create({
  row: {
    ...asDiv,
    width: '100%',
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 40,
    cursor: 'pointer',
  },
  off: { opacity: 0.5, cursor: 'default' },
  title: { ...inheritFont, fontSize: 14, ...weight(400), color: color.ink },
});

// Something that is on or off, under a field (show the password): a checkbox and what
// it does. The whole row is the target.
export function CheckRow({ on, title, disabled = false, onToggle }: Props): ReactElement {
  return (
    <Tap
      role="checkbox"
      checked={on}
      disabled={disabled}
      onPress={onToggle}
      style={[s.row, disabled && s.off]}
    >
      <Checkbox checked={on} strong />
      <View style={asDiv}>
        <Text style={s.title}>{title}</Text>
      </View>
    </Tap>
  );
}
