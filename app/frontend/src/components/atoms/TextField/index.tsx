// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { StyleSheet, TextInput } from 'react-native';
import { useOff } from '../../../ui/off';
import { useSubmit } from '../../../ui/submit';
import { color, inheritFont, inputEdge, noOutline, radiusSm, weight } from '../../../ui/tokens';
import { caret } from '../../../ui/caret';

export const fieldStyle = StyleSheet.create({
  // The design's field: grey and filled, without an edge at rest; focus draws a 2 px ink
  // ring. The ring is the focus ring, so the browser's own outline stays off.
  field: {
    ...inheritFont,
    width: '100%',
    minHeight: 48,
    paddingVertical: 0,
    borderRadius: radiusSm,
    ...noOutline,
    backgroundColor: color.surface2,
    color: color.ink,
    fontSize: 16, // no iOS focus zoom
    ...weight(400),
    ...inputEdge(0, color.ink, 12),
    transitionProperty: 'box-shadow',
    transitionDuration: 'var(--dur-fast)',
    transitionTimingFunction: 'var(--ease)',
  },
  big: { fontSize: 20, ...weight(600) },
  focused: inputEdge(2, color.ink, 12),
});

const exactProps = { autoCapitalize: 'none', autoCorrect: false, spellCheck: false } as const;

interface Props {
  readonly id: string;
  readonly value: string;
  readonly onChangeText: (text: string) => void;
  readonly placeholder?: string | undefined;
  readonly maxLength?: number | undefined;
  // A password: hidden as it is typed.
  readonly secure?: boolean | undefined;
  readonly inputMode?: 'text' | 'url' | 'numeric' | undefined;
  readonly autoComplete?: 'off' | 'new-password' | undefined;
  // What is typed is exact (a host, a user name, a password, a link): the phone keyboard
  // must not capitalise, correct or underline it.
  readonly exact?: boolean | undefined;
  // Room kept clear at its right for a button drawn over it.
  readonly padRight?: number | undefined;
}

// A free-standing text input in the design's field style. Enter sends the form it is in.
export function TextField({ secure, exact = false, padRight, ...props }: Props): ReactElement {
  const [focused, setFocused] = useState(false);
  const submit = useSubmit();
  const off = useOff();
  return (
    <TextInput
      {...caret}
      {...props}
      {...(exact ? exactProps : {})}
      editable={!off}
      // Out of the tab order while off, as a disabled fieldset's field (the web's prop).
      {...({ focusable: !off } as object)}
      secureTextEntry={secure === true}
      placeholderTextColor={color.ink3}
      onSubmitEditing={submit}
      onFocus={() => {
        setFocused(true);
      }}
      onBlur={() => {
        setFocused(false);
      }}
      style={[
        fieldStyle.field,
        focused && fieldStyle.focused,
        padRight !== undefined && { paddingRight: padRight },
      ]}
    />
  );
}
