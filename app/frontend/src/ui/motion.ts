// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Motion that repeats (a spinner, the equalizer bars). On the web it is a CSS animation, as
// before React Native; motion.native.ts drives the same with Animated. Nothing moves for
// people who asked their system for less motion.
import { useEffect, useState } from 'react';
import { StyleSheet } from 'react-native';
import { startTrail, step } from './trail';

// react-native-web writes a style's keyframes only from StyleSheet.create: given inline,
// animationKeyframes is dropped and nothing moves. Each motion is compiled once, by value.
const made = new Map<string, Record<string, unknown>>();
function sheet(style: Record<string, unknown>): Record<string, unknown> {
  const key = JSON.stringify(style);
  let one = made.get(key);
  if (!one) {
    one = StyleSheet.create({ s: style }).s;
    made.set(key, one);
  }
  return one;
}

const QUERY = '(prefers-reduced-motion: reduce)';

// Whether the system asks for less motion, following a change.
export function useReducedMotion(): boolean {
  const [reduced, setReduced] = useState(() => window.matchMedia(QUERY).matches);
  useEffect(() => {
    const media = window.matchMedia(QUERY);
    const changed = (): void => {
      setReduced(media.matches);
    };
    media.addEventListener('change', changed);
    return () => {
      media.removeEventListener('change', changed);
    };
  }, []);
  return reduced;
}

// A full turn every `ms`, for ever.
export function useSpin(ms: number): Record<string, unknown> {
  const reduced = useReducedMotion();
  if (reduced) return {};
  return sheet({
    animationKeyframes: [{ to: { transform: 'rotate(360deg)' } }],
    animationDuration: `${ms}ms`,
    animationTimingFunction: 'linear',
    animationIterationCount: 'infinite',
  });
}

// Fading to half and back every `ms`: a placeholder that waits (a skeleton row).
export function useBreathe(ms: number): Record<string, unknown> {
  const reduced = useReducedMotion();
  if (reduced) return {};
  return sheet({
    animationKeyframes: [{ '0%': { opacity: 1 }, '50%': { opacity: 0.5 }, '100%': { opacity: 1 } }],
    animationDuration: `${ms}ms`,
    animationTimingFunction: 'ease-in-out',
    animationIterationCount: 'infinite',
  });
}

// Up to full height and back down to 40% every `ms`, from the bottom, starting `delay` ms
// late.
export function useBounce(ms: number, delay: number): Record<string, unknown> {
  const reduced = useReducedMotion();
  const base = { transformOrigin: 'bottom' };
  if (reduced) return base;
  return sheet({
    ...base,
    animationKeyframes: [
      {
        '0%, 100%': { transform: 'scaleY(0.4)' },
        '50%': { transform: 'scaleY(1)' },
      },
    ],
    animationDuration: `${ms}ms`,
    animationTimingFunction: 'ease-in-out',
    animationIterationCount: 'infinite',
    animationDelay: `${delay}ms`,
  });
}

// The web UI's durations and curves (theme/GlobalStyle.ts), by name.
export type Pace = 'fast' | 'base' | 'enter' | 'exit';
export type Curve = 'ease' | 'enter' | 'exit';

// Where an element starts when it comes on screen, as a CSS animation's `from`.
export interface From {
  readonly opacity?: number;
  readonly translateX?: number | string;
  readonly translateY?: number;
  readonly scale?: number;
}

const px = (v: number | string): string => (typeof v === 'number' ? `${v}px` : v);

function fromCss(from: From): Record<string, unknown> {
  const moves = [
    from.translateX === undefined ? '' : `translateX(${px(from.translateX)})`,
    from.translateY === undefined ? '' : `translateY(${px(from.translateY)})`,
    from.scale === undefined ? '' : `scale(${from.scale})`,
  ].filter(Boolean);
  return {
    ...(from.opacity === undefined ? {} : { opacity: from.opacity }),
    ...(moves.length > 0 ? { transform: moves.join(' ') } : {}),
  };
}

// An element coming on screen from `from`, once, as a CSS animation. A delay holds it at
// `from` until then (animation-fill-mode backwards). Less motion asked for ends it at once
// (the global rule in theme/GlobalStyle.ts).
export function useEnter(
  from: From,
  pace: Pace,
  curve: Curve = 'ease',
  delay = 0
): Record<string, unknown> {
  return sheet({
    animationKeyframes: [{ from: fromCss(from) }],
    animationDuration: `var(--dur-${pace})`,
    animationTimingFunction: curve === 'ease' ? 'var(--ease)' : `var(--ease-${curve})`,
    ...(delay > 0 ? { animationDelay: `${delay}ms`, animationFillMode: 'backwards' } : {}),
  });
}

// A page's body as it changes level (`key`): a deeper one slides in from the right as iOS
// pushes a page, one it came from slides back in from the left. Null until the first change.
export function usePush(key: string | undefined): Record<string, unknown> | null {
  const [at, setAt] = useState(() => ({ trail: startTrail(key), turn: 0 }));
  if (at.trail.keys.at(-1) !== key) setAt({ trail: step(at.trail, key), turn: at.turn + 1 });
  // A CSS animation runs again only under another name, which is made of its frames: every
  // other one starts from an opacity no eye tells from none.
  const style = useEnter(
    { opacity: at.turn % 2 === 0 ? 0 : 0.001, translateX: at.trail.way * 16 },
    'base',
    'enter'
  );
  return at.turn === 0 ? null : style;
}

// A number that eases to each new value. On the web the style's CSS transition does the
// easing (fadeIn, easeTransform), so it is the value itself.
export function useEased(value: number, _pace: Pace, _curve: Curve = 'ease'): number {
  return value;
}

// A rotation in degrees that eases to each new value (a chevron turning over), for a
// transform; the CSS transition does the easing on the web.
export function useTurn(deg: number, _pace: Pace): string {
  return `${deg}deg`;
}

// One thing fading in over another as `on` turns true (a logo over its lettermark): the
// coming one eases in over --dur-base, the other is gone at once.
export function useCrossfade(on: boolean): {
  readonly coming: Record<string, unknown>;
  readonly going: Record<string, unknown>;
} {
  return {
    coming: {
      opacity: on ? 1 : 0,
      transitionProperty: 'opacity',
      transitionDuration: 'var(--dur-base)',
      transitionTimingFunction: 'var(--ease)',
    },
    going: on ? { opacity: 0 } : {},
  };
}
