// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
  type ScrollEvent,
  type ScrollViewInstance,
} from 'react-native';
import { Stepper } from '../../atoms/Stepper';
import { stepProps } from '../../../ui/keys';
import { ring, usedKeyboard } from '../../../ui/Tap';
import {
  asDiv,
  color,
  inheritFont,
  noLayer,
  noScrollbar,
  radius,
  weight,
  wheel,
  wheelItem,
} from '../../../ui/tokens';
import { isTV } from '../../../ui/tv';

// How high one number stands, and how many are in view.
export const ITEM = 44;
const IN_VIEW = 5;
const SCROLL_MS = 16;

const s = StyleSheet.create({
  column: { ...asDiv, width: 90, height: IN_VIEW * ITEM, borderRadius: radius },
  scroll: { flex: 1, ...noScrollbar, ...noLayer, ...wheel },
  // The first and the last number can stand in the middle too.
  content: { paddingVertical: ((IN_VIEW - 1) / 2) * ITEM },
  item: { height: ITEM, alignItems: 'center', justifyContent: 'center', ...wheelItem },
  number: { ...inheritFont, ...weight(500), fontSize: 21, color: color.ink3 },
  chosen: { ...weight(700), fontSize: 30, color: color.ink },
  still: { alignItems: 'center', gap: 4 },
});

interface Props {
  readonly label: string;
  readonly values: readonly number[];
  readonly value: number;
  readonly format: (value: number) => string;
  readonly onChange: (value: number) => void;
}

// The scroll position and the chosen number, each following the other: scrolling chooses the
// number that comes to the middle, and a number chosen another way (a tap, a key) is brought
// there at once, so it passes no other number on its way.
function useWheel({ values, value, onChange }: Pick<Props, 'values' | 'value' | 'onChange'>) {
  const scroller = useRef<ScrollViewInstance | null>(null);
  const at = values.indexOf(value);
  const inMiddle = useRef(-1);
  useEffect(() => {
    if (at === inMiddle.current) return;
    inMiddle.current = at;
    scroller.current?.scrollTo({ y: at * ITEM, animated: false });
  }, [at]);
  const onScroll = (e: ScrollEvent) => {
    const index = Math.round(e.nativeEvent.contentOffset.y / ITEM);
    const next = values[index];
    if (next === undefined || index === inMiddle.current) return;
    inMiddle.current = index;
    onChange(next);
  };
  const step = (by: number) => {
    const next = values[at + by];
    if (next !== undefined) onChange(next);
  };
  return { scroller, at, onScroll, step };
}

// One wheel of numbers. To a screen reader and the keyboard it is one control with a value; a
// remote, which cannot spin it, gets − and + beside the number.
export function Wheel({ label, values, value, format, onChange }: Props): ReactElement {
  const { scroller, at, onScroll, step } = useWheel({ values, value, onChange });
  const [focused, setFocused] = useState(false);
  // Where it opens, once: the app would take a new offset in the middle of a spin.
  const [start] = useState(() => ({ x: 0, y: at * ITEM }));
  if (isTV())
    return (
      <View style={s.still}>
        <Text style={[s.number, s.chosen]}>{format(value)}</Text>
        <Stepper
          label={label}
          value={at}
          max={values.length - 1}
          step={1}
          onChange={(index) => onChange(values[index] ?? value)}
        />
      </View>
    );
  return (
    <View
      focusable
      aria-label={label}
      aria-valuemin={values.at(0)}
      aria-valuemax={values.at(-1)}
      aria-valuenow={value}
      aria-valuetext={format(value)}
      {...stepProps(step)}
      onFocus={() => setFocused(usedKeyboard())}
      onBlur={() => setFocused(false)}
      style={[s.column, focused && ring]}
    >
      <ScrollView
        ref={scroller}
        aria-hidden
        tabIndex={-1}
        nestedScrollEnabled
        showsVerticalScrollIndicator={false}
        snapToInterval={ITEM}
        decelerationRate="fast"
        scrollEventThrottle={SCROLL_MS}
        contentOffset={start}
        onScroll={onScroll}
        style={s.scroll}
        contentContainerStyle={s.content}
      >
        {values.map((n) => (
          <Pressable key={n} tabIndex={-1} onPress={() => onChange(n)} style={s.item}>
            <Text style={[s.number, n === value && s.chosen]}>{format(n)}</Text>
          </Pressable>
        ))}
      </ScrollView>
    </View>
  );
}
