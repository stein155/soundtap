// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { unstable_createElement } from 'react-native';
import { fieldStyle } from '.';

// The browser's <input>, styled as React Native styles are.
function Input(props: Record<string, unknown>): ReactElement {
  return unstable_createElement('input', props);
}

interface Props {
  readonly id: string;
  // "HH:MM", 24-hour.
  readonly value: string;
  readonly onChangeText: (time: string) => void;
  // The time as the thing a card is about (the alarm's): larger and bolder.
  readonly big?: boolean;
}

// A time of day in the field style. The browser's own time input picks it on the web;
// TimeField.native.tsx is the app's.
export function TimeField({ id, value, onChangeText, big = false }: Props): ReactElement {
  const [focused, setFocused] = useState(false);
  return (
    <Input
      id={id}
      type="time"
      value={value}
      onChange={(e: { target: { value: string } }) => {
        onChangeText(e.target.value);
      }}
      onFocus={() => {
        setFocused(true);
      }}
      onBlur={() => {
        setFocused(false);
      }}
      style={[fieldStyle.field, big && fieldStyle.big, focused && fieldStyle.focused]}
    />
  );
}
