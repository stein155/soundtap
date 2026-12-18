// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState } from 'react';
import {
  Animated,
  Pressable,
  StyleSheet,
  type LayoutChangeEvent,
  type StyleProp,
  type ViewStyle,
} from 'react-native';
import { CURVE, MS } from './curves';
import { useInTopLayer } from './layerTop';
import { useReducedMotion } from './motion';
import { color } from './tokens';
import { isTV } from './tv';
import type { TVFocus, TVFocusLook } from './tvFocusTypes';

export type { TVFocus, TVFocusLook } from './tvFocusTypes';

// On a TV the focus is drawn as Google TV draws it, with no ring: a row lights up, a tile
// grows a little over a shadow, a round button fills and grows. It eases in and out, as
// the focus moves, so the eye can follow it from across the room.
const GROW: Record<TVFocus, number> = { row: 1, tile: 1.06, round: 1.12 };
const shadow = { boxShadow: '0 10px 24px rgba(0, 0, 0, 0.45)' };

// A button no wider than an icon's is a round one (its width as laid out); the rest are
// rows.
const ROUND_MAX = 72;

// A TV's button scales with its focus: the animated Pressable takes the moving style.
export const FocusPressable = isTV() ? Animated.createAnimatedComponent(Pressable) : Pressable;

// A layer's dim is no stop for the remote. Android lets an accessible view take the focus
// whatever its tabIndex says, and a dim over the whole screen took the remote's focus and
// kept it there; a remote's back closes the layer instead. (The web's typings leave
// focusable out of Pressable's props.)
export const tvSkip = (): object => (isTV() ? { accessible: false, focusable: false } : {});

const OFF: TVFocusLook = { on: false, lit: false, props: {}, style: undefined, glow: null };

function useTVFocusOn(
  given: TVFocus | undefined,
  preferred: boolean | undefined,
  focused: boolean,
  own: StyleProp<ViewStyle>
): TVFocusLook {
  const [narrow, setNarrow] = useState(false);
  const [lit] = useState(() => new Animated.Value(0));
  // Under a layer the page keeps its focus; only the top layer shows it (ui/layerTop.ts).
  const onTop = useInTopLayer();
  const reduced = useReducedMotion();
  const shown = focused && onTop;
  useEffect(() => {
    const run = Animated.timing(lit, {
      toValue: shown ? 1 : 0,
      duration: reduced ? 0 : MS.fast,
      easing: CURVE.ease,
      useNativeDriver: true,
    });
    run.start();
    return () => run.stop();
  }, [shown, reduced, lit]);
  const kind = given ?? (narrow ? 'round' : 'row');
  const grow = GROW[kind];
  const props = {
    ...(given === undefined
      ? {
          onLayout: (e: LayoutChangeEvent) => {
            setNarrow(e.nativeEvent.layout.width <= ROUND_MAX);
          },
        }
      : {}),
    // Asked for once its layer is on top: a sheet's rows are drawn before it opens, and
    // asking then lands nowhere; the change asks again (React Native's requestFocus).
    ...(preferred === true ? { hasTVPreferredFocus: onTop } : {}),
  };
  const style = [
    grow !== 1 && {
      transform: [{ scale: lit.interpolate({ inputRange: [0, 1], outputRange: [1, grow] }) }],
    },
    shown && kind === 'tile' && shadow,
  ];
  // A row's light keeps the button's own corners.
  const corners = { borderRadius: StyleSheet.flatten(own)?.borderRadius ?? 0 };
  const glow =
    kind === 'tile' ? null : (
      <Animated.View
        pointerEvents="none"
        style={[
          StyleSheet.absoluteFill,
          kind === 'round' ? s.round : [s.row, corners],
          { opacity: lit },
        ]}
      />
    );
  return { on: true, lit: shown, props, style, glow };
}

// A phone's buttons skip all of it: whether the app runs on a TV never changes.
export const useTVFocus: (
  given: TVFocus | undefined,
  preferred: boolean | undefined,
  focused: boolean,
  own: StyleProp<ViewStyle>
) => TVFocusLook = isTV() ? useTVFocusOn : () => OFF;

const s = StyleSheet.create({
  row: { backgroundColor: color.tvLit },
  round: { backgroundColor: color.tvLitRound, borderRadius: 999 },
});
