// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Flush } from '../../../../ui/flush';
import { mark } from '../../../../ui/mark';
import { Tap } from '../../../../ui/Tap';
import {
  asDiv,
  bleed,
  color,
  gutter,
  inheritFont,
  pullBottom,
  safeBottom,
  sticky,
  weight,
  wrapAnywhere,
} from '../../../../ui/tokens';

const s = StyleSheet.create({
  // docked: a column that fills the page down to Connect at its bottom (the first-run page).
  form: { ...asDiv, flexDirection: 'column', gap: 16 },
  docked: { flexGrow: 1, flexShrink: 0, flexBasis: 'auto' },
  // As the design's join sheet: "show password" right under its field, Connect 14 px under
  // that.
  underField: { ...asDiv, marginTop: -16 },
  submit: { ...asDiv, marginTop: -2 },
  // Refresh sits under the network list at the right, as in Stockholm.
  refresh: { ...asDiv, alignSelf: 'flex-end' },
  none: { ...asDiv, gap: 6, padding: 4 },
  noneTitle: { ...inheritFont, fontSize: 16, ...weight(600), color: color.ink },
  // One line of the Wi-Fi cards: a glyph, the network and what goes with it on the right.
  row: {
    ...asDiv,
    width: '100%',
    minHeight: 52,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 8,
    paddingHorizontal: gutter,
  },
  pick: { cursor: 'pointer' },
  off: { opacity: 0.45 },
  hover: { backgroundColor: color.surface2 },
  glyph: {
    ...asDiv,
    width: 22,
    height: 22,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
  },
  text: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
  },
  name: { ...inheritFont, ...wrapAnywhere, fontSize: 15, color: color.ink },
  // The network in use, in the weight the design gives it, and its signal and address.
  current: weight(600),
  detail: { ...inheritFont, marginTop: 2, fontSize: 12, color: color.ink3 },
  // The lock and the chevron after a network's name.
  trail: { ...asDiv, flexShrink: 0, flexDirection: 'row', alignItems: 'center', gap: 14 },
  // The join sheet's own layout: the form under its header.
  sheet: {
    ...asDiv,
    gap: 12,
    paddingTop: 4,
    paddingHorizontal: 16,
    paddingBottom: safeBottom(28),
  },
  // Connect at the bottom of the screen, on the page's own grey, clear of the home
  // indicator; a long list scrolls under it. The negative margins undo the page's gutter
  // and its bottom padding.
  dock: {
    ...asDiv,
    ...sticky,
    bottom: 0,
    zIndex: 1,
    gap: 12,
    marginTop: 'auto',
    marginHorizontal: bleed,
    marginBottom: pullBottom(28),
    paddingTop: 12,
    paddingHorizontal: gutter,
    paddingBottom: safeBottom(28),
    backgroundColor: color.bg,
  },
});

// A row's glyph is drawn 22 px, its lines a touch bolder than an icon's own.
export const GLYPH = { width: 22, height: 22, strokeWidth: 1.8 } as const;

// join: the form that joins a network (the setup page spaces it as a form, not a block).
export function Form({
  docked = false,
  join = true,
  children,
}: {
  readonly docked?: boolean | undefined;
  readonly join?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <View {...(join ? mark('join-form') : {})} style={[s.form, docked && s.docked]}>
      {children}
    </View>
  );
}

export function UnderField({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.underField}>{children}</View>;
}

export function Submit({ children }: { readonly children: ReactNode }): ReactElement {
  return (
    <View style={s.submit}>
      <Flush.Provider value>{children}</Flush.Provider>
    </View>
  );
}

export function Refresh({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.refresh}>{children}</View>;
}

export function NoNetworks({
  title,
  children,
}: {
  readonly title: string;
  readonly children?: ReactNode;
}): ReactElement {
  return (
    <View style={s.none}>
      <Text role="heading" aria-level={3} style={s.noneTitle}>
        {title}
      </Text>
      {children}
    </View>
  );
}

export function Row({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.row}>{children}</View>;
}

// A network to pick: the whole row is the button.
export function PickRow({
  onPress,
  disabled,
  children,
}: {
  readonly onPress: () => void;
  readonly disabled?: boolean | undefined;
  readonly children: ReactNode;
}): ReactElement {
  return (
    <Tap
      onPress={onPress}
      disabled={disabled}
      style={[s.row, s.pick, disabled === true && s.off]}
      hoveredStyle={s.hover}
    >
      {children}
    </Tap>
  );
}

export function Glyph({ children }: { readonly children: ReactNode }): ReactElement {
  return (
    <View aria-hidden style={s.glyph}>
      {children}
    </View>
  );
}

// The network's name, and under it, for the one in use, its signal and address.
export function RowText({
  children,
  current = false,
  detail,
}: {
  readonly children: ReactNode;
  readonly current?: boolean;
  readonly detail?: ReactNode;
}): ReactElement {
  return (
    <View style={s.text}>
      <Text style={[s.name, current && s.current]}>{children}</Text>
      {detail !== undefined && <Text style={s.detail}>{detail}</Text>}
    </View>
  );
}

export function Trail({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.trail}>{children}</View>;
}

export function SheetBody({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.sheet}>{children}</View>;
}

export function Dock({ children }: { readonly children: ReactNode }): ReactElement {
  return <View style={s.dock}>{children}</View>;
}
