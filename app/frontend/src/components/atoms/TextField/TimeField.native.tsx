// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of TimeField.tsx: "HH:MM" typed in a field until the app has a time
// picker of its own. Only a whole, valid time is passed on.
import { useState, type ReactElement } from 'react';
import { TextInput } from 'react-native';
import { color } from '../../../ui/tokens';
import { fieldStyle } from '.';
import { caret } from '../../../ui/caret';

interface Props {
  readonly id: string;
  readonly value: string;
  readonly onChangeText: (time: string) => void;
  // The time as the thing a card is about (the alarm's): larger and bolder.
  readonly big?: boolean;
}

const TIME = /^(?:[01]\d|2[0-3]):[0-5]\d$/u;

export function TimeField({ id, value, onChangeText, big = false }: Props): ReactElement {
  const [typed, setTyped] = useState(value);
  const [focused, setFocused] = useState(false);
  return (
    <TextInput
      {...caret}
      id={id}
      value={focused ? typed : value}
      keyboardType="numbers-and-punctuation"
      maxLength={5}
      placeholder="07:00"
      placeholderTextColor={color.ink3}
      onChangeText={(text) => {
        setTyped(text);
        if (TIME.test(text)) onChangeText(text);
      }}
      onFocus={() => {
        setTyped(value);
        setFocused(true);
      }}
      onBlur={() => {
        setFocused(false);
      }}
      style={[fieldStyle.field, big && fieldStyle.big, focused && fieldStyle.focused]}
    />
  );
}
