// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement, type RefObject } from 'react';
import { StyleSheet, Text, TextInput, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { HitArea } from '../../../ui/HitArea';
import { searchRole } from '../../../ui/roles';
import { mark } from '../../../ui/mark';
import { Tap } from '../../../ui/Tap';
import {
  asDiv,
  bleed,
  color,
  contrastEdge,
  css,
  gutter,
  inheritFont,
  noAppearance,
  noOutline,
  radius,
  weight,
} from '../../../ui/tokens';
import { caret } from '../../../ui/caret';

// A field that can take and leave the focus.
export interface Focusable {
  focus: () => void;
  blur: () => void;
}

const s = StyleSheet.create({
  // The field as the design draws it: a grey rounded well with the magnifier in front.
  box: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    height: 40,
    paddingLeft: 12,
    paddingRight: 4,
    backgroundColor: color.surface2,
    borderRadius: radius,
  },
  // The focus line belongs to the whole field, not to the bare input inside it; edged as well
  // for high contrast, which drops the shadow (tokens).
  focused: { boxShadow: `inset 0 0 0 1.5px ${color.ink}`, ...contrastEdge(2) },
  input: {
    ...inheritFont,
    ...noOutline,
    ...noAppearance,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    borderWidth: 0,
    paddingVertical: 1,
    paddingHorizontal: 2,
    backgroundColor: 'transparent',
    color: color.ink,
    // 16px: iOS zooms the page into any input set smaller, and stays zoomed.
    fontSize: 16,
    ...weight(500),
  },
  // A small grey disc with a white cross, in a target big enough for a finger.
  clear: {
    ...asDiv,
    position: 'relative',
    flexShrink: 0,
    width: 32,
    height: 32,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'pointer',
  },
  disc: {
    width: 18,
    height: 18,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 999,
    backgroundColor: color.ink3,
  },
  discHover: { backgroundColor: color.ink },
  // The way to a station TuneIn does not list: a row of its own under the results.
  link: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    width: css('calc(100% + 2 * var(--page-gutter, 0px))'),
    minHeight: 60,
    marginTop: 12,
    marginHorizontal: bleed,
    paddingVertical: 8,
    paddingHorizontal: gutter,
    backgroundColor: color.surface,
    boxShadow: `0 -1px 0 ${color.border}, 0 1px 0 ${color.border}`,
    cursor: 'pointer',
  },
  linkPressed: { backgroundColor: color.surface2 },
  linkText: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  linkTitle: { ...inheritFont, fontSize: 15, ...weight(600), color: color.ink },
  linkSub: { ...inheritFont, marginTop: 2, fontSize: 12, ...weight(400), color: color.ink3 },
});

// The search field under the top bar. Enter ("Search" on a phone keyboard) puts the
// keyboard away so the results show.
export function SearchBox({
  inputRef,
  value,
  onChangeText,
  onClear,
  placeholder,
  clearLabel,
}: {
  readonly inputRef: RefObject<Focusable | null>;
  readonly value: string;
  readonly onChangeText: (text: string) => void;
  readonly onClear: () => void;
  readonly placeholder: string;
  readonly clearLabel: string;
}): ReactElement {
  const [focused, setFocused] = useState(false);
  return (
    <View {...searchRole} style={[s.box, focused && s.focused]}>
      <Icon.search
        width={18}
        height={18}
        aria-hidden="true"
        style={{ display: 'block', flexShrink: 0, color: color.ink3 }}
      />
      <TextInput
        {...caret}
        {...mark('search-input')}
        ref={(el) => {
          inputRef.current = el;
        }}
        value={value}
        onChangeText={onChangeText}
        onSubmitEditing={() => inputRef.current?.blur()}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        placeholder={placeholder}
        placeholderTextColor={color.ink3}
        aria-label={placeholder}
        inputMode="search"
        enterKeyHint="search"
        autoCapitalize="none"
        autoCorrect={false}
        spellCheck={false}
        style={s.input}
      />
      {value !== '' && (
        <Tap label={clearLabel} onPress={onClear} style={s.clear}>
          {({ hovered }) => (
            <>
              <HitArea />
              <View style={[s.disc, hovered && s.discHover]}>
                <Icon.close
                  width={10}
                  height={10}
                  strokeWidth={3.5}
                  style={{ display: 'block', color: color.surface }}
                />
              </View>
            </>
          )}
        </Tap>
      )}
    </View>
  );
}

export function LinkRow({
  onPress,
  title,
  sub,
}: {
  readonly onPress: () => void;
  readonly title: string;
  readonly sub: string;
}): ReactElement {
  return (
    <Tap onPress={onPress} style={s.link} pressedStyle={s.linkPressed}>
      <Icon.link
        width={22}
        height={22}
        aria-hidden="true"
        style={{ display: 'block', flexShrink: 0, color: color.ink }}
      />
      <View style={s.linkText}>
        <Text style={s.linkTitle}>{title}</Text>
        <Text style={s.linkSub}>{sub}</Text>
      </View>
      <Icon.chevron
        width={18}
        height={18}
        aria-hidden="true"
        style={{ display: 'block', flexShrink: 0, color: color.ink3 }}
      />
    </Tap>
  );
}
