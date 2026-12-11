// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Children, cloneElement, isValidElement, type ReactElement, type ReactNode } from 'react';
import { StyleSheet, Text, type StyleProp, type ViewStyle } from 'react-native';
import { useFlush } from '../../../ui/flush';
import { Tap } from '../../../ui/Tap';
import { asDiv, asInlineFlex, color, inheritFont, radius, weight } from '../../../ui/tokens';

export type ButtonVariant =
  'primary' | 'stockholm' | 'ghost' | 'danger' | 'destructive' | 'delete' | 'inline' | 'dashed';

// An outlined button's edge, drawn inset so nothing moves when it thickens on a press.
const edge = (width: number, colour: string): string => `inset 0 0 0 ${width}px ${colour}`;

const s = StyleSheet.create({
  // Stockholm has one button: flat, 54 px, radius 7, small capitals, no lift or shadow.
  // Solid dims when pressed; outlined thickens its border.
  box: {
    ...asDiv,
    ...asInlineFlex,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
    minHeight: 54,
    padding: 11,
    borderRadius: radius,
    cursor: 'pointer',
  },
  label: {
    ...inheritFont,
    fontSize: 11,
    ...weight(700),
    letterSpacing: 0.2,
    textTransform: 'uppercase',
    textAlign: 'center',
  },
  grow: { flexGrow: 1, flexShrink: 1, flexBasis: '0%' },
  full: { width: '100%' },
  solid: { backgroundColor: color.accent, color: color.onAccent },
  solidPressed: { opacity: 0.7 },
  ink: { backgroundColor: 'transparent', color: color.ink, boxShadow: edge(1.5, color.ink) },
  inkPressed: { boxShadow: edge(3, color.ink) },
  danger: {
    backgroundColor: 'transparent',
    color: color.danger,
    boxShadow: edge(1.5, color.danger),
  },
  dangerPressed: { boxShadow: edge(3, color.danger) },
  // The confirm of an action that erases (Forget): solid, in the danger colour.
  destructive: { backgroundColor: color.danger },
  delete: { marginTop: 14 },
  inline: { flexShrink: 0, minHeight: 32, paddingVertical: 7, paddingHorizontal: 12 },
  dashed: { marginTop: 10 },
  // Full width, with the gap the design leaves above a stand-alone action.
  wide: { width: '100%', marginTop: 12 },
  flush: { marginTop: 0 },
  // The smaller size that fits beside other content (a playlist's header).
  small: {
    alignSelf: 'flex-start',
    marginTop: 6,
    minHeight: 40,
    paddingVertical: 7,
    paddingHorizontal: 18,
  },
  disabled: { opacity: 0.4, cursor: 'default' },
});

const looks = {
  primary: { style: [s.grow, s.solid], pressed: s.solidPressed, text: color.onAccent },
  stockholm: { style: [s.full, s.solid], pressed: s.solidPressed, text: color.onAccent },
  danger: { style: [s.grow, s.danger], pressed: s.dangerPressed, text: color.danger },
  destructive: { style: [s.full, s.destructive], pressed: s.solidPressed, text: '#ffffff' },
  ghost: { style: [s.ink], pressed: s.inkPressed, text: color.ink },
  delete: { style: [s.full, s.delete, s.danger], pressed: s.dangerPressed, text: color.danger },
  inline: { style: [s.ink, s.inline], pressed: s.inkPressed, text: color.ink },
  dashed: { style: [s.full, s.dashed, s.ink], pressed: s.inkPressed, text: color.ink },
} as const;

interface Props {
  readonly variant?: ButtonVariant;
  // Full width, with the gap the design leaves above a stand-alone action.
  readonly wide?: boolean | undefined;
  // The smaller size that fits beside other content (a playlist's header).
  readonly small?: boolean | undefined;
  readonly onPress?: (() => void) | undefined;
  readonly disabled?: boolean | undefined;
  readonly busy?: boolean | undefined;
  readonly label?: string | undefined;
  // The button that sends its form: marked for the web UI's form styles (data-submit).
  readonly submit?: boolean | undefined;
  // Where the button sits in what holds it (a margin, a size of its own there).
  readonly style?: StyleProp<ViewStyle>;
  readonly children: ReactNode;
}

function Look({
  variant = 'primary',
  wide,
  small,
  onPress,
  disabled,
  busy,
  label,
  submit,
  href,
  style,
  children,
}: Props & { readonly href?: string }): ReactElement {
  const look = looks[variant];
  const flush = useFlush();
  return (
    <Tap
      mark={submit === true ? 'submit' : undefined}
      label={label}
      onPress={onPress}
      disabled={disabled}
      busy={busy}
      href={href}
      style={[
        s.box,
        look.style,
        wide === true && s.wide,
        wide === true && flush && s.flush,
        small === true && s.small,
        disabled === true && s.disabled,
        style,
      ]}
      pressedStyle={look.pressed}
    >
      {/* Words take the button's type and colour; an icon takes its colour too (the web's
          currentColor, which the app has no cascade for) unless it brings its own. */}
      {Children.map(children, (child): ReactNode => {
        if (typeof child === 'string' || typeof child === 'number')
          return <Text style={[s.label, { color: look.text }]}>{child}</Text>;
        if (isValidElement<{ color?: string }>(child) && child.props.color === undefined)
          return cloneElement(child, { color: look.text });
        return child;
      })}
    </Tap>
  );
}

export function Button(props: Props): ReactElement {
  return <Look {...props} />;
}

// A link that looks like a button: a page elsewhere, opened in a new tab.
export function ButtonLink(props: Props & { readonly href: string }): ReactElement {
  return <Look {...props} />;
}
