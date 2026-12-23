// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  type StyleProp,
  type ViewStyle,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useEscape } from '../../../hooks/useEscape';
import { ChoiceList } from '../ChoiceList';
import { color, gutter, radius, weight } from '../../../ui/tokens';
import { Window } from '../../../ui/Window';
import type { PickerProps } from './types';

const s = StyleSheet.create({
  text: { fontSize: 16, ...weight(400), color: color.ink },
  backdrop: { flex: 1, justifyContent: 'flex-end', backgroundColor: 'rgba(0, 0, 0, 0.4)' },
  sheet: {
    maxHeight: '70%',
    paddingTop: 12,
    paddingHorizontal: gutter,
    borderTopLeftRadius: radius * 2,
    borderTopRightRadius: radius * 2,
    backgroundColor: color.bg,
  },
});

// The app's side of the browser's <select>: the field shows the chosen option, and a tap
// brings the options up from the bottom as a list to pick from, as Android's own picker
// does; a tap outside it leaves the choice as it was.
export function Picker<V extends string>({
  label,
  value,
  options,
  onChange,
  disabled,
  style,
  // The app draws no focus ring around a picker, so it has no use for these.
  focusedStyle: _focusedStyle,
  onFocusChange: _onFocusChange,
}: PickerProps<V> & {
  readonly style: StyleProp<ViewStyle>;
  readonly focusedStyle: StyleProp<ViewStyle>;
  // Told when the focus comes and goes (a label over an invisible select draws the ring).
  readonly onFocusChange?: ((focused: boolean) => void) | undefined;
}): ReactElement {
  const [open, setOpen] = useState(false);
  const { bottom } = useSafeAreaInsets();
  useEscape(open, () => setOpen(false));
  const chosen = options.find((o) => o.value === value);
  return (
    <>
      <Pressable
        role="button"
        aria-label={label}
        disabled={disabled}
        onPress={() => setOpen(true)}
        style={[style, { justifyContent: 'center' }]}
      >
        <Text style={s.text} numberOfLines={1}>
          {chosen?.label}
        </Text>
      </Pressable>
      <Window
        visible={open}
        transparent
        animationType="slide"
        onRequestClose={() => setOpen(false)}
      >
        <Pressable style={s.backdrop} onPress={() => setOpen(false)}>
          <Pressable style={[s.sheet, { paddingBottom: bottom + 16 }]}>
            <ScrollView>
              <ChoiceList
                label={label}
                value={value}
                options={options}
                onChange={(picked) => {
                  setOpen(false);
                  onChange(picked);
                }}
              />
            </ScrollView>
          </Pressable>
        </Pressable>
      </Window>
    </>
  );
}
