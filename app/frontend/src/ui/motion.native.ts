// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of motion.ts: the same repeating motion with Animated.
import { useEffect, useEffectEvent, useState } from 'react';
import { AccessibilityInfo, Animated, Easing } from 'react-native';
import { CURVE, MS, type Curve, type Pace } from './curves';
import { startTrail, step } from './trail';

export function useReducedMotion(): boolean {
  const [reduced, setReduced] = useState(false);
  useEffect(() => {
    void AccessibilityInfo.isReduceMotionEnabled().then(setReduced);
    const sub = AccessibilityInfo.addEventListener('reduceMotionChanged', setReduced);
    return () => sub.remove();
  }, []);
  return reduced;
}

// \`value\` runs from 0 to 1 every \`ms\` with \`easing\`, for ever, after a first \`delay\`
// (as CSS's animation-delay, which waits once).
function useLoop(
  reduced: boolean,
  ms: number,
  delay: number,
  easing: (t: number) => number
): Animated.Value {
  const [value] = useState(() => new Animated.Value(0));
  useEffect(() => {
    if (reduced) return undefined;
    const run = Animated.sequence([
      Animated.delay(delay),
      Animated.loop(
        Animated.timing(value, { toValue: 1, duration: ms, easing, useNativeDriver: true })
      ),
    ]);
    run.start();
    return () => run.stop();
  }, [reduced, value, ms, delay, easing]);
  return value;
}

type Moving<T extends number | string> = Animated.AnimatedInterpolation<T>;

export function useSpin(ms: number): { transform?: { rotate: Moving<string> }[] } {
  const reduced = useReducedMotion();
  const value = useLoop(reduced, ms, 0, (t) => Easing.linear(t));
  if (reduced) return {};
  const rotate = value.interpolate({ inputRange: [0, 1], outputRange: ['0deg', '360deg'] });
  return { transform: [{ rotate }] };
}

const easeInOut = Easing.inOut((t) => Easing.ease(t));

export function useBreathe(ms: number): { opacity?: Moving<number> } {
  const reduced = useReducedMotion();
  const value = useLoop(reduced, ms, 0, easeInOut);
  if (reduced) return {};
  return { opacity: value.interpolate({ inputRange: [0, 0.5, 1], outputRange: [1, 0.5, 1] }) };
}

export function useBounce(
  ms: number,
  delay: number
): { transformOrigin: 'bottom'; transform?: { scaleY: Moving<number> }[] } {
  const reduced = useReducedMotion();
  const value = useLoop(reduced, ms, delay, easeInOut);
  const base = { transformOrigin: 'bottom' as const };
  if (reduced) return base;
  const scaleY = value.interpolate({ inputRange: [0, 0.5, 1], outputRange: [0.4, 1, 0.4] });
  return { ...base, transform: [{ scaleY }] };
}

// The web UI's durations and curves (theme/GlobalStyle.ts --dur-*, --ease*).
export { CURVE, MS, type Curve, type Pace } from './curves';

export interface From {
  readonly opacity?: number;
  // A length in the app; a CSS length (a variable) stands for the page gutter.
  readonly translateX?: number | string;
  readonly translateY?: number;
  readonly scale?: number;
}

// The same entrance as the web's CSS animation: from `from` to where the element stands,
// once, after `delay`, holding `from` until then.
export function useEnter(
  from: From,
  pace: Pace,
  curve: Curve = 'ease',
  delay = 0
): {
  opacity?: Moving<number>;
  transform?: (
    { translateX: Moving<number> } | { translateY: Moving<number> } | { scale: Moving<number> }
  )[];
} {
  const reduced = useReducedMotion();
  const [value] = useState(() => new Animated.Value(0));
  // An entrance runs once, when the element comes, with what it was given then.
  const enter = useEffectEvent(() => {
    const run = Animated.sequence([
      Animated.delay(delay),
      Animated.timing(value, {
        toValue: 1,
        duration: reduced ? 0 : MS[pace],
        easing: CURVE[curve],
        useNativeDriver: true,
      }),
    ]);
    run.start();
    return run;
  });
  useEffect(() => {
    const run = enter();
    return () => run.stop();
  }, []);
  const at = (start: number, end: number) =>
    value.interpolate({ inputRange: [0, 1], outputRange: [start, end] });
  const x = typeof from.translateX === 'string' ? 16 : from.translateX;
  const transform = [
    ...(x === undefined ? [] : [{ translateX: at(x, 0) }]),
    ...(from.translateY === undefined ? [] : [{ translateY: at(from.translateY, 0) }]),
    ...(from.scale === undefined ? [] : [{ scale: at(from.scale, 1) }]),
  ];
  return {
    ...(from.opacity === undefined ? {} : { opacity: at(from.opacity, 1) }),
    ...(transform.length > 0 ? { transform } : {}),
  };
}

// The web's usePush (motion.ts). Each change has a value of its own, so the new level is
// drawn from its start at once: one set back to it would show the level in place for a frame.
export function usePush(
  key: string | undefined
): { opacity: Animated.Value; transform: { translateX: Moving<number> }[] } | null {
  const reduced = useReducedMotion();
  const [at, setAt] = useState(() => ({ trail: startTrail(key), value: new Animated.Value(1) }));
  if (at.trail.keys.at(-1) !== key)
    setAt({ trail: step(at.trail, key), value: new Animated.Value(0) });
  const { trail, value } = at;
  const enter = useEffectEvent(() => {
    const run = Animated.timing(value, {
      toValue: 1,
      duration: reduced ? 0 : MS.base,
      easing: CURVE.enter,
      useNativeDriver: true,
    });
    run.start();
    return run;
  });
  useEffect(() => {
    const run = enter();
    return () => run.stop();
  }, [value]);
  if (trail.way === 0) return null;
  const translateX = value.interpolate({ inputRange: [0, 1], outputRange: [trail.way * 16, 0] });
  return { opacity: value, transform: [{ translateX }] };
}

// A number that eases to each new value over the web's duration and curve (what a CSS
// transition does there): a knob sliding, a thumb growing, a picture fading in.
export function useEased(value: number, pace: Pace, curve: Curve = 'ease'): Animated.Value {
  const reduced = useReducedMotion();
  const [eased] = useState(() => new Animated.Value(value));
  useEffect(() => {
    const run = Animated.timing(eased, {
      toValue: value,
      duration: reduced ? 0 : MS[pace],
      easing: CURVE[curve],
      useNativeDriver: true,
    });
    run.start();
    return () => run.stop();
  }, [eased, value, pace, curve, reduced]);
  return eased;
}

export function useTurn(deg: number, pace: Pace): Moving<string> {
  const eased = useEased(deg, pace);
  return eased.interpolate({ inputRange: [0, 360], outputRange: ['0deg', '360deg'] });
}

// The web's crossfade (motion.ts) with Animated: the coming one eases in over the web's
// duration while the other eases out, so nothing blinks to the tile between them.
export function useCrossfade(on: boolean): {
  readonly coming: { opacity: Animated.Value };
  readonly going: { opacity: Moving<number> };
} {
  const shown = useEased(on ? 1 : 0, 'base');
  return {
    coming: { opacity: shown },
    going: { opacity: shown.interpolate({ inputRange: [0, 1], outputRange: [1, 0] }) },
  };
}
