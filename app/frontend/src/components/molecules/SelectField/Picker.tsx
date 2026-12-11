// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createElement, useState, type ReactElement } from 'react';
import { unstable_createElement, type StyleProp, type ViewStyle } from 'react-native';
import type { PickerProps } from './types';

// The browser's <select>, styled as React Native styles are. Its options are the
// browser's own list (a wheel on an iPhone).
function Select(props: Record<string, unknown>): ReactElement {
  return unstable_createElement('select', props);
}

export function Picker<V extends string>({
  id,
  label,
  value,
  options,
  onChange,
  disabled,
  style,
  focusedStyle,
  onFocusChange,
}: PickerProps<V> & {
  readonly style: StyleProp<ViewStyle>;
  readonly focusedStyle: StyleProp<ViewStyle>;
  // Told when the focus comes and goes (a label over an invisible select draws the ring).
  readonly onFocusChange?: ((focused: boolean) => void) | undefined;
}): ReactElement {
  const [focused, setFocused] = useState(false);
  return (
    <Select
      id={id}
      value={value}
      aria-label={id === undefined ? label : undefined}
      disabled={disabled}
      onChange={(e: { target: { value: string } }) => {
        // The select only offers these options: the one picked is always among them.
        const picked = options.find((o) => o.value === e.target.value);
        if (picked) onChange(picked.value);
      }}
      onFocus={() => {
        setFocused(true);
        onFocusChange?.(true);
      }}
      onBlur={() => {
        setFocused(false);
        onFocusChange?.(false);
      }}
      style={[style, focused && focusedStyle]}
    >
      {options.map((o) => createElement('option', { key: o.value, value: o.value }, o.label))}
    </Select>
  );
}
