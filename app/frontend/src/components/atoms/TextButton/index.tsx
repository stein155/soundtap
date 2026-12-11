// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View, type StyleProp, type ViewStyle } from 'react-native';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  // As a <button>, it centres its text when it is given more height than the text needs.
  button: {
    ...asDiv,
    // The hit area below is laid out from the button itself.
    position: 'relative',
    alignSelf: 'flex-start',
    justifyContent: 'center',
    alignItems: 'flex-start',
    cursor: 'pointer',
  },
  off: { cursor: 'default' },
  // The text is 16px tall; a finger needs 44. Grow the hit area, not the layout.
  hit: { position: 'absolute', top: -14, bottom: -14, left: 0, right: 0 },
  text: {
    ...weight(600),
    fontSize: 13,
    color: color.ink,
    textAlign: 'left',
    textDecorationLine: 'underline',
  },
  textOff: { color: color.ink3 },
});

// Stockholm's underlined link inside a form; it acts, so it is a button.
export function TextButton({
  children,
  onPress,
  disabled = false,
  label,
  expanded,
  controls,
  style,
}: {
  readonly children: ReactNode;
  readonly onPress: () => void;
  readonly disabled?: boolean;
  readonly label?: string | undefined;
  readonly expanded?: boolean | undefined;
  readonly controls?: string | undefined;
  // Where it stands among what is around it (a margin, more height for a finger).
  readonly style?: StyleProp<ViewStyle>;
}): ReactElement {
  return (
    <Tap
      label={label}
      onPress={onPress}
      disabled={disabled}
      expanded={expanded}
      controls={controls}
      style={[s.button, disabled && s.off, style]}
    >
      <View style={s.hit} />
      <Text style={[s.text, disabled && s.textOff]}>{children}</Text>
    </Tap>
  );
}
