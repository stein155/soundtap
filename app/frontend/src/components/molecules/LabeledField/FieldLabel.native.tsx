// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of FieldLabel.tsx: the words above the field.
import type { ReactElement } from 'react';
import { Text, type StyleProp, type TextStyle } from 'react-native';

interface Props {
  readonly htmlFor: string;
  readonly style: StyleProp<TextStyle>;
  readonly children: string;
}

export function FieldLabel({ htmlFor, style, children }: Props): ReactElement {
  return (
    <Text nativeID={`${htmlFor}-label`} style={style}>
      {children}
    </Text>
  );
}
