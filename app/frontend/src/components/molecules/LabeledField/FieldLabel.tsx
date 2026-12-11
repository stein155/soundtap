// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { unstable_createElement, type StyleProp, type TextStyle } from 'react-native';

interface Props {
  // The control it names.
  readonly htmlFor: string;
  readonly style: StyleProp<TextStyle>;
  readonly children: string;
}

// The browser's <label for>: a press on it focuses its field, and it names the field.
// React Native has no such element; FieldLabel.native.tsx is the app's.
function Label(props: Record<string, unknown>): ReactElement {
  return unstable_createElement('label', props);
}

export function FieldLabel({ htmlFor, style, children }: Props): ReactElement {
  return (
    <Label htmlFor={htmlFor} style={style}>
      {children}
    </Label>
  );
}
