// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The part of React Native the shared components use, as react-native-web draws it here:
// tsconfig.json points `react-native` at this file for the web.
// React Native's own types declare timers and other globals for a phone, which the web UI
// must not get; the phone app (tsconfig.app.json) checks the same components against those
// full types.
import type {
  ComponentType,
  KeyboardEvent,
  PointerEvent,
  ReactElement,
  ReactNode,
  Ref,
} from 'react';
import type { LoadedImage } from './imageSize';

export type Style = Record<string, unknown>;
export type ViewStyle = Style;
export type TextStyle = Style;
export type StyleProp<T> = T | false | null | undefined | readonly StyleProp<T>[];

export interface Accessible {
  role?: string | undefined;
  'aria-label'?: string | undefined;
  'aria-level'?: number | undefined;
  'aria-hidden'?: boolean | undefined;
  'aria-expanded'?: boolean | undefined;
  'aria-controls'?: string | undefined;
  'aria-busy'?: boolean | undefined;
  'aria-checked'?: boolean | undefined;
  'aria-pressed'?: boolean | undefined;
  'aria-haspopup'?: 'dialog' | 'menu' | undefined;
  'aria-current'?: 'page' | 'step' | undefined;
  // data-testid on the web: what the browser tests find an element by.
  testID?: string | undefined;
  nativeID?: string | undefined;
  // data-* attributes on the web.
  dataSet?: Record<string, string> | undefined;
  children?: ReactNode | undefined;
}

// A box's place once laid out (onLayout).
export interface LayoutChangeEvent {
  nativeEvent: { layout: { x: number; y: number; width: number; height: number } };
}

// Where a scroller stands (onScroll).
export interface ScrollEvent {
  nativeEvent: { contentOffset: { x: number; y: number } };
}

// A scroller as react-native-web gives it to a ref.
export interface ScrollViewInstance {
  scrollTo: (to: { x?: number; y?: number; animated?: boolean }) => void;
  getScrollableNode: () => HTMLElement | null;
}

export const View: ComponentType<
  Accessible & {
    style?: StyleProp<ViewStyle>;
    ref?: Ref<HTMLElement | null> | undefined;
    focusable?: boolean | undefined;
    tabIndex?: 0 | -1 | undefined;
    onLayout?: ((e: LayoutChangeEvent) => void) | undefined;
    'aria-valuemin'?: number | undefined;
    'aria-valuemax'?: number | undefined;
    'aria-valuenow'?: number | undefined;
    'aria-valuetext'?: string | undefined;
    onPointerDown?: ((e: PointerEvent<HTMLElement>) => void) | undefined;
    onPointerMove?: ((e: PointerEvent<HTMLElement>) => void) | undefined;
    onPointerUp?: ((e: PointerEvent<HTMLElement>) => void) | undefined;
    onPointerCancel?: (() => void) | undefined;
    onPointerEnter?: (() => void) | undefined;
    onPointerLeave?: (() => void) | undefined;
    onKeyDown?: ((e: KeyboardEvent<HTMLElement>) => void) | undefined;
    onFocus?: (() => void) | undefined;
    onBlur?: (() => void) | undefined;
    pointerEvents?: 'auto' | 'none' | 'box-none' | 'box-only' | undefined;
  }
>;
export const Text: ComponentType<
  Accessible & {
    style?: StyleProp<TextStyle>;
    numberOfLines?: number | undefined;
    selectable?: boolean | undefined;
  }
>;
export const Pressable: ComponentType<
  Accessible & {
    onPress?: (() => void) | undefined;
    onFocus?: (() => void) | undefined;
    onBlur?: (() => void) | undefined;
    disabled?: boolean | undefined;
    onHoverIn?: (() => void) | undefined;
    onLongPress?: (() => void) | undefined;
    delayLongPress?: number | undefined;
    onHoverOut?: (() => void) | undefined;
    tabIndex?: 0 | -1 | undefined;
    hitSlop?: number | undefined;
    onKeyDown?: ((e: KeyboardEvent<HTMLElement>) => void) | undefined;
    href?: string | undefined;
    hrefAttrs?: { target?: string; rel?: string } | undefined;
    style?: StyleProp<ViewStyle> | ((state: { pressed: boolean }) => StyleProp<ViewStyle>);
  }
>;
// A value that drives a style over time, and what is drawn from it.
export interface AnimatedInterpolation {
  readonly interpolated: true;
}
export declare class AnimatedValue {
  public constructor(value: number);
  public setValue(value: number): void;
  public interpolate(config: {
    inputRange: number[];
    outputRange: number[] | string[];
  }): AnimatedInterpolation;
}
export interface CompositeAnimationT {
  start: (done?: (result: { finished: boolean }) => void) => void;
  stop: () => void;
}
// The types under Animated's name, as React Native's own.
export declare namespace Animated {
  type Value = AnimatedValue;
  type CompositeAnimation = CompositeAnimationT;
}
// eslint-disable-next-line @typescript-eslint/no-redeclare -- the value beside its types
export const Animated: {
  View: ComponentType<
    Accessible & {
      style?: StyleProp<ViewStyle>;
      tabIndex?: 0 | -1 | undefined;
      pointerEvents?: 'auto' | 'none' | 'box-none' | 'box-only' | undefined;
      onLayout?: ((e: LayoutChangeEvent) => void) | undefined;
    } & PanHandlers
  >;
  Value: typeof AnimatedValue;
  timing: (
    value: AnimatedValue,
    config: {
      toValue: number;
      duration: number;
      easing?: ((t: number) => number) | undefined;
      useNativeDriver: boolean;
    }
  ) => CompositeAnimationT;
  parallel: (animations: CompositeAnimationT[]) => CompositeAnimationT;
};
export const Easing: {
  bezier: (x1: number, y1: number, x2: number, y2: number) => (t: number) => number;
  linear: (t: number) => number;
  ease: (t: number) => number;
  quad: (t: number) => number;
  inOut: (f: (t: number) => number) => (t: number) => number;
};
export const AccessibilityInfo: { isReduceMotionEnabled: () => Promise<boolean> };

// A drag: how far and how fast the finger has moved since it came down, where it is, and
// where it was when the responder took it.
export interface PanResponderGestureState {
  x0: number;
  moveX: number;
  numberActiveTouches: number;
  dx: number;
  dy: number;
  vx: number;
  vy: number;
}
// What a view hands the responder system to follow a finger on it.
export type PanHandlers = Partial<Record<`on${string}`, unknown>>;
type GestureHandler<R> = (e: unknown, gesture: PanResponderGestureState) => R;
export const PanResponder: {
  create: (config: {
    onStartShouldSetPanResponder?: GestureHandler<boolean>;
    onMoveShouldSetPanResponder?: GestureHandler<boolean>;
    onMoveShouldSetPanResponderCapture?: GestureHandler<boolean>;
    onPanResponderGrant?: GestureHandler<void>;
    onPanResponderTerminationRequest?: GestureHandler<boolean>;
    onPanResponderMove?: GestureHandler<void>;
    onPanResponderRelease?: GestureHandler<void>;
    onPanResponderTerminate?: GestureHandler<void>;
  }) => { panHandlers: PanHandlers };
};
export const Image: ComponentType<
  Accessible & {
    source: { uri: string };
    alt?: string | undefined;
    resizeMode?: 'cover' | 'contain' | 'stretch' | 'center' | undefined;
    style?: StyleProp<Style>;
    onLoad?: ((e: LoadedImage) => void) | undefined;
    onError?: (() => void) | undefined;
  }
>;
export const ScrollView: ComponentType<
  Accessible & {
    style?: StyleProp<ViewStyle>;
    contentContainerStyle?: StyleProp<ViewStyle>;
    horizontal?: boolean | undefined;
    showsHorizontalScrollIndicator?: boolean | undefined;
    showsVerticalScrollIndicator?: boolean | undefined;
    onScroll?: ((e: ScrollEvent) => void) | undefined;
    // The app only: the web snaps by its style (tokens.ts, wheel).
    snapToInterval?: number | undefined;
    decelerationRate?: 'fast' | 'normal' | undefined;
    nestedScrollEnabled?: boolean | undefined;
    contentOffset?: { x: number; y: number } | undefined;
    tabIndex?: 0 | -1 | undefined;
    scrollEventThrottle?: number | undefined;
    ref?: Ref<ScrollViewInstance | null> | undefined;
    onLayout?: ((e: LayoutChangeEvent) => void) | undefined;
    onContentSizeChange?: ((width: number, height: number) => void) | undefined;
    keyboardShouldPersistTaps?: 'always' | 'never' | 'handled' | undefined;
    children?: ReactNode;
  }
>;
export const TextInput: ComponentType<
  Accessible & {
    id?: string | undefined;
    editable?: boolean | undefined;
    value: string;
    onChangeText: (text: string) => void;
    onSubmitEditing?: (() => void) | undefined;
    onFocus?: (() => void) | undefined;
    onBlur?: (() => void) | undefined;
    placeholder?: string | undefined;
    placeholderTextColor?: string | undefined;
    maxLength?: number | undefined;
    secureTextEntry?: boolean | undefined;
    inputMode?: 'text' | 'url' | 'numeric' | 'decimal' | 'search' | undefined;
    autoFocus?: boolean | undefined;
    enterKeyHint?: 'search' | 'go' | 'done' | undefined;
    ref?: Ref<{ focus: () => void; blur: () => void }> | undefined;
    autoComplete?: 'off' | 'new-password' | undefined;
    autoCapitalize?: 'none' | undefined;
    autoCorrect?: boolean | undefined;
    spellCheck?: boolean | undefined;
    style?: StyleProp<TextStyle>;
  }
>;
// react-native-web's way to draw an element React Native has no component for.
// eslint-disable-next-line @typescript-eslint/naming-convention -- react-native-web's name
export function unstable_createElement(type: string, props: Record<string, unknown>): ReactElement;
export const StyleSheet: {
  create: <T extends Record<string, Style>>(styles: T) => T;
  absoluteFill: Style;
  flatten: (style: StyleProp<ViewStyle>) => ViewStyle;
};
export const Linking: { openURL: (url: string) => Promise<unknown> };
export const Modal: ComponentType<{
  visible: boolean;
  transparent?: boolean | undefined;
  animationType?: 'none' | 'fade' | 'slide' | undefined;
  statusBarTranslucent?: boolean | undefined;
  navigationBarTranslucent?: boolean | undefined;
  onShow?: (() => void) | undefined;
  onRequestClose?: (() => void) | undefined;
  children?: ReactNode;
}>;
export function useWindowDimensions(): { width: number; height: number; fontScale: number };
export const Vibration: { vibrate: (ms: number) => void };
export const Platform: { OS: 'web' | 'ios' | 'android' };
export const Appearance: { getColorScheme: () => 'light' | 'dark' | null | undefined };
