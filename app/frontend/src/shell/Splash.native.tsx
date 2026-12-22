// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement } from 'react';
import { Animated, Easing, StyleSheet, useWindowDimensions, View } from 'react-native';
import Svg, { Circle, G, Path } from 'react-native-svg';
import { useReducedMotion } from '../ui/motion.native';
import { color, insetTop, safeTop } from '../ui/tokens.native';

// The app's splash (design 29, "Splash"): the logo stands still in the middle, as the
// system's splash drew it, until the app is ready. Then it is the only thing that moves: it
// shrinks into the middle of the header bar, which comes up under it, and fades into the
// page's title there while the page comes up. No hard cut. With less motion asked for, the
// whole fades. Only at a cold start.
const DOTS = [
  { cx: 152, cy: 76, o: 1 },
  { cx: 168, cy: 100, o: 1 },
  { cx: 176, cy: 128, o: 1 },
  { cx: 172, cy: 48, o: 0.6 },
  { cx: 196, cy: 76, o: 0.6 },
  { cx: 210, cy: 108, o: 0.6 },
  { cx: 214, cy: 142, o: 0.6 },
] as const;
const LOGO = { width: 162, height: 172 };
// In the bar the logo is about as tall as the title's line.
const SMALL = 22 / LOGO.height;
// The whole way, from ready to the page alone on the screen; the steps along it as parts
// of it: the logo in the bar (450 ms), faded into the title (600 ms).
const OUT_MS = 800;
const IN_BAR = 450 / OUT_MS;
const INTO_TITLE = 600 / OUT_MS;
const QUIET_MS = 200;

const s = StyleSheet.create({
  cover: { ...StyleSheet.absoluteFill, alignItems: 'center', justifyContent: 'center' },
  ground: { ...StyleSheet.absoluteFill, backgroundColor: color.bg },
  bar: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    height: safeTop(56),
    backgroundColor: color.surface,
  },
});

function Logo(): ReactElement {
  return (
    <Svg width={LOGO.width} height={LOGO.height} viewBox="60 40 162 172">
      <Path d="M124 60V176" fill="none" stroke={color.ink} strokeWidth={16} strokeLinecap="round" />
      <Circle cx={96} cy={176} r={28} fill="none" stroke={color.ink} strokeWidth={16} />
      <G fill={color.ink}>
        {DOTS.map((d) => (
          <Circle key={`${d.cx}-${d.cy}`} cx={d.cx} cy={d.cy} r={8} fillOpacity={d.o} />
        ))}
      </G>
    </Svg>
  );
}

export function Splash({ ready }: { readonly ready: boolean }): ReactElement | null {
  const [at] = useState(() => new Animated.Value(0));
  const quiet = useReducedMotion();
  const { height } = useWindowDimensions();
  const [gone, setGone] = useState(false);
  useEffect(() => {
    if (!ready) return undefined;
    const out = Animated.timing(at, {
      toValue: 1,
      duration: quiet ? QUIET_MS : OUT_MS,
      easing: quiet ? (t: number) => Easing.linear(t) : Easing.out((t) => Easing.cubic(t)),
      useNativeDriver: true,
    });
    out.start(() => setGone(true));
    return () => out.stop();
  }, [ready, at, quiet]);
  if (gone) return null;
  // From the middle of the screen to the middle of the bar.
  const rise = insetTop + 28 - height / 2;
  const toBar = { inputRange: [0, IN_BAR, 1], extrapolate: 'clamp' as const };
  const logo = quiet
    ? {}
    : {
        opacity: at.interpolate({
          inputRange: [0, IN_BAR, INTO_TITLE, 1],
          outputRange: [1, 1, 0, 0],
        }),
        transform: [
          { translateY: at.interpolate({ ...toBar, outputRange: [0, rise, rise] }) },
          { scale: at.interpolate({ ...toBar, outputRange: [1, SMALL, SMALL] }) },
        ],
      };
  // The bar comes up as the logo goes to it; the ground under both makes way for the page
  // once the logo is there.
  const bar = { opacity: quiet ? 0 : at.interpolate({ ...toBar, outputRange: [0, 1, 1] }) };
  const cover = {
    opacity: at.interpolate({
      inputRange: quiet ? [0, 1] : [0, IN_BAR, 1],
      outputRange: quiet ? [1, 0] : [1, 1, 0],
    }),
  };
  return (
    <Animated.View
      pointerEvents={ready ? 'none' : 'auto'}
      aria-label="SoundTap"
      role="img"
      style={[s.cover, cover]}
    >
      <View style={s.ground} />
      <Animated.View style={[s.bar, bar]} />
      <Animated.View style={logo}>
        <Logo />
      </Animated.View>
    </Animated.View>
  );
}
