// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, type ReactElement, type ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import type { Measured } from '../../../ui/measure';
import { focusButton } from '../../../ui/menuKeys';
import { Tap } from '../../../ui/Tap';
import { asDiv, bleed, color, ellipsis, inheritFont, noWrap, radius } from '../../../ui/tokens';

const s = StyleSheet.create({
  entry: { ...asDiv, marginHorizontal: bleed },
  bar: {
    ...asDiv,
    paddingVertical: 12,
    paddingHorizontal: 16,
    backgroundColor: color.surface,
    boxShadow: `0 1px 0 ${color.border}`,
  },
  field: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    width: '100%',
    height: 40,
    paddingHorizontal: 12,
    borderRadius: radius,
    backgroundColor: color.surface2,
    cursor: 'pointer',
  },
  row: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 52,
    paddingHorizontal: 16,
    borderTopWidth: 1,
    borderStyle: 'solid',
    borderColor: color.border,
    backgroundColor: color.surface,
  },
  pressed: { backgroundColor: color.surface3 },
  text: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    fontSize: 15,
  },
});

const glyph = (size: number, stroke: number, c: string) =>
  ({
    width: size,
    height: size,
    strokeWidth: stroke,
    'aria-hidden': 'true',
    style: { display: 'block', flexShrink: 0, color: c },
  }) as const;

// The bar on a sheet, above the list: out to the sheet's edges.
export function EntryRow({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.entry}>{children}</View>;
}

type Props = { readonly label: string } & (
  { onPress: () => void; takeFocus?: boolean } | { href: string }
);

// Whether the field takes focus as it opens; a link never does.
const wantsFocus = (props: Props): boolean => 'onPress' in props && props.takeFocus === true;

// The first row on a service's page: a grey field in a white bar that opens the real
// search, or a row that opens another app.
export function SearchEntry(props: Props): ReactElement {
  const box = useRef<Measured>(null);
  const { label } = props;
  const takeFocus = wantsFocus(props);
  useEffect(() => {
    if (takeFocus) focusButton(box.current);
  }, [takeFocus]);
  if ('href' in props) {
    const { href } = props;
    return (
      <Tap href={href} style={s.row} pressedStyle={s.pressed}>
        <Icon.search {...glyph(22, 1.8, color.ink)} />
        <Text numberOfLines={1} style={[s.text, { color: color.ink }]}>
          {label}
        </Text>
        <Icon.external {...glyph(18, 2, color.ink3)} />
      </Tap>
    );
  }
  const { onPress } = props;
  return (
    <View ref={box} style={s.bar}>
      <Tap onPress={onPress} style={s.field} pressedStyle={s.pressed}>
        <Icon.search {...glyph(18, 2, color.ink3)} />
        <Text numberOfLines={1} style={[s.text, { color: color.ink3 }]}>
          {label}
        </Text>
      </Tap>
    </View>
  );
}
