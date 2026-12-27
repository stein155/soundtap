// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// A button as the web UI draws them: the ring only for the keyboard (as :focus-visible),
// and a pressed look the caller picks.
import { useState, type KeyboardEvent, type ReactElement, type ReactNode } from 'react';
import { Linking, Platform, Vibration, type StyleProp, type ViewStyle } from 'react-native';
import { keyProps } from './keys';
import { linkProps } from './link';
import { useOff } from './off';
import { currentProps, popupProps, pressedProps, tapRole } from './roles';
import { mark } from './mark';
import { useRingColour } from './ring';
import { color } from './tokens';
import { FocusPressable, useTVFocus, type TVFocus } from './tvFocus';

// Whether the last input was a key: the ring shows for keyboard focus only. In the app a
// touch never focuses a button, so a focus is a remote's D-pad or a keyboard's arrow.
let keyboard = Platform.OS !== 'web';
if (Platform.OS === 'web' && typeof document !== 'undefined') {
  document.addEventListener(
    'keydown',
    () => {
      keyboard = true;
    },
    true
  );
  document.addEventListener(
    'pointerdown',
    () => {
      keyboard = false;
    },
    true
  );
}

// Whether the focus came from a key, for a control that draws its own ring.
export const usedKeyboard = (): boolean => keyboard;

export const ring: ViewStyle = {
  outlineWidth: 2,
  outlineStyle: 'solid',
  outlineColor: color.focus,
  outlineOffset: 2,
};

interface Props {
  readonly label?: string | undefined;
  readonly onPress?: (() => void) | undefined;
  // What holding it does (a short buzz with it), and after how long; the press that ends
  // a hold does nothing more. The menu key or Shift+F10 is a hold from the keyboard.
  readonly onLongPress?: (() => void) | undefined;
  readonly delayLongPress?: number | undefined;
  readonly disabled?: boolean | undefined;
  // A button that opens and closes something: whether it is open, and what it is.
  readonly expanded?: boolean | undefined;
  readonly controls?: string | undefined;
  // The row of the page showing (aria-current).
  readonly current?: boolean | undefined;
  // What it opens: a dialog or a menu (aria-haspopup).
  readonly popup?: 'dialog' | 'menu' | undefined;
  // Whether what it started is still running (aria-busy).
  readonly busy?: boolean | undefined;
  // A link instead of a button: where it goes, opened in a new tab on the web and by the
  // system in the app.
  readonly href?: string | undefined;
  // With href, on the web: a file to save under this name instead of a page to open.
  readonly download?: string | undefined;
  readonly testID?: string | undefined;
  // A data-* attribute for the web UI's remaining CSS (ui/mark.ts).
  readonly mark?: string | undefined;
  // A row that is a switch or one of a group's radios, and whether it is on.
  readonly role?: 'button' | 'switch' | 'radio' | 'checkbox' | 'menuitemradio';
  readonly checked?: boolean | undefined;
  // A toggle button and whether it is on (aria-pressed; the web only).
  readonly pressed?: boolean | undefined;
  // How far past its edges a small control still takes a touch, in the app (HitArea is
  // the web's).
  readonly hitSlop?: number | undefined;
  // Leaves the focus where it is (a field's eye: the phone's keyboard stays up).
  readonly keepFocus?: boolean | undefined;
  // In a radio group only the checked radio is a tab stop; keys move between them (web).
  readonly tabIndex?: 0 | -1 | undefined;
  readonly onKeyDown?: ((e: KeyboardEvent<HTMLElement>) => void) | undefined;
  readonly style: StyleProp<ViewStyle>;
  readonly pressedStyle?: StyleProp<ViewStyle>;
  // Under a mouse pointer: the web UI's :hover.
  readonly hoveredStyle?: StyleProp<ViewStyle>;
  // On a TV: where the remote's focus starts on the screen it is on.
  readonly preferredFocus?: boolean | undefined;
  // On a TV: how the focus shows (by default from its width: ui/tvFocus.native.tsx).
  readonly tvFocus?: TVFocus | undefined;
  // While the keyboard's focus is on it (a button that only the keyboard brings out).
  readonly focusStyle?: StyleProp<ViewStyle>;
  // Or drawn from whether a pointer is over it (a part of it that darkens on hover), or the
  // keyboard's focus is on it.
  readonly children: ReactNode | ((state: { hovered: boolean; focused: boolean }) => ReactNode);
}

// A hold, with a short buzz, and the keys of a tap: the menu key or Shift+F10 holds it.
// react-native-web presses a button, a switch, a radio or a checkbox on Space's keyup, as
// the <button> these rows were did, and marks the keydown handled; a menu's radio item
// takes it here.
function useTapKeys({
  role,
  disabled,
  onPress,
  onLongPress,
  onKeyDown,
}: Pick<Props, 'role' | 'disabled' | 'onPress' | 'onLongPress' | 'onKeyDown'>): {
  held: (() => void) | undefined;
  keys: (e: KeyboardEvent<HTMLElement>) => void;
} {
  const held =
    onLongPress &&
    (() => {
      onLongPress();
      Vibration.vibrate(20);
    });
  const hold = (e: KeyboardEvent<HTMLElement>): boolean => {
    if (!held || disabled === true || !(e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')))
      return false;
    e.preventDefault();
    held();
    return true;
  };
  const keys =
    role === 'button'
      ? (e: KeyboardEvent<HTMLElement>) => {
          onKeyDown?.(e);
          hold(e);
        }
      : (e: KeyboardEvent<HTMLElement>) => {
          onKeyDown?.(e);
          if (hold(e)) return;
          if (e.defaultPrevented || e.key !== ' ' || disabled === true) return;
          e.preventDefault();
          onPress?.();
        };
  return { held, keys };
}

// The web's: a press that does not take the focus from the field it sits on. An app's
// press never takes it.
const keepFocusProps = {
  onMouseDown: (e: { preventDefault: () => void }) => {
    e.preventDefault();
  },
} as object;

// The button's look: its own, hovered, pressed, and its ring (none on a TV, whose look
// moves on its own: tv.style; a press there is a click of the remote).
function tapLook(
  {
    style,
    pressedStyle,
    hoveredStyle,
    focusStyle,
  }: Pick<Props, 'style' | 'pressedStyle' | 'hoveredStyle' | 'focusStyle'>,
  state: {
    hovered: boolean;
    pressed: boolean;
    ringOn: boolean;
    tv: boolean;
    ringColour: string | undefined;
  }
): StyleProp<ViewStyle> {
  const { hovered, pressed, ringOn, tv, ringColour } = state;
  return [
    style,
    hovered && hoveredStyle,
    pressed && pressedStyle,
    ringOn && !tv && ring,
    ringOn && focusStyle,
    ringOn && !tv && ringColour !== undefined && { outlineColor: ringColour },
  ];
}

// A press: the app opens a link itself, where the web's <a> follows it.
function follow(href: string | undefined, onPress: (() => void) | undefined): void {
  if (href !== undefined && Platform.OS !== 'web') void Linking.openURL(href);
  onPress?.();
}

export function Tap({
  label,
  onPress,
  onLongPress,
  delayLongPress,
  disabled: off,
  expanded,
  controls,
  current,
  popup,
  busy,
  href,
  download,
  testID,
  mark: marked,
  role = 'button',
  checked,
  pressed: on,
  hitSlop,
  keepFocus,
  tabIndex,
  onKeyDown,
  style,
  pressedStyle,
  hoveredStyle,
  focusStyle,
  preferredFocus,
  tvFocus,
  children,
}: Props): ReactElement {
  // A control in a part of a form that is switched off is too (ui/off.ts).
  const inOff = useOff();
  const disabled = off === true || inOff;
  const [ringOn, setRing] = useState(false);
  const [hovered, setHovered] = useState(false);
  const ringColour = useRingColour();
  const tv = useTVFocus(tvFocus, preferredFocus, ringOn, style);
  const { held, keys } = useTapKeys({ role, disabled, onPress, onLongPress, onKeyDown });
  const look = (pressed: boolean) =>
    tapLook(
      { style, pressedStyle, hoveredStyle, focusStyle },
      { hovered: hovered && !disabled, pressed, ringOn, tv: tv.on, ringColour }
    );
  return (
    <FocusPressable
      role={tapRole(role)}
      aria-checked={checked}
      {...pressedProps(on)}
      {...popupProps(popup)}
      {...currentProps(current === true)}
      hitSlop={hitSlop}
      {...(keepFocus === true ? keepFocusProps : {})}
      // Only the web has a tab order: Android would take -1 for a button that does nothing.
      tabIndex={Platform.OS === 'web' ? tabIndex : undefined}
      {...keyProps(keys)}
      {...(href === undefined ? {} : linkProps(href, download))}
      aria-label={label}
      aria-busy={busy}
      testID={testID}
      {...(marked === undefined ? {} : mark(marked))}
      disabled={disabled}
      aria-expanded={expanded}
      aria-controls={controls}
      onLongPress={held}
      delayLongPress={delayLongPress}
      onPress={() => follow(href, onPress)}
      {...tv.props}
      onFocus={() => setRing(keyboard)}
      onBlur={() => setRing(false)}
      onHoverIn={() => setHovered(true)}
      onHoverOut={() => setHovered(false)}
      style={tv.on ? [look(false), tv.style] : ({ pressed }: { pressed: boolean }) => look(pressed)}
    >
      {tv.glow}
      {typeof children === 'function'
        ? children({ hovered: hovered && !disabled, focused: tv.on ? tv.lit : ringOn })
        : children}
    </FocusPressable>
  );
}
