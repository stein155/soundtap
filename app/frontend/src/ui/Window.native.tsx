// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useState, type ReactElement, type ReactNode } from 'react';
import { Animated, Modal, Platform, StyleSheet, useWindowDimensions, View } from 'react-native';
import { FullWindowOverlay } from 'react-native-screens';
import { CURVE, MS } from './curves';
import { useReducedMotion } from './motion';
import { useNoticesIn } from './notices';
import { color } from './tokens';

interface Props {
  readonly visible: boolean;
  readonly transparent?: boolean | undefined;
  readonly animationType?: 'none' | 'fade' | 'slide' | undefined;
  // Called once the window is on the screen.
  readonly onShow?: (() => void) | undefined;
  // The phone's back (Android), or VoiceOver's escape gesture (iOS).
  readonly onRequestClose: () => void;
  readonly children: ReactNode;
}

const s = StyleSheet.create({
  fill: { flex: 1 },
  solid: { backgroundColor: color.bg },
  notices: StyleSheet.absoluteFill,
});

// iOS presents one Modal at a time from a screen: a second one beside it (the presets from
// now playing) never came up, without an error, while the app took it for open, so its
// button did nothing from then on. A view over the whole window has no such limit: the one
// opened last lies on top, as the web page's layers do. It has no motion of its own, so
// what Modal's animationType does is done here.
function IosWindow({
  visible,
  transparent = false,
  animationType = 'none',
  onShow,
  onRequestClose,
  children,
}: Props): ReactElement | null {
  const { height } = useWindowDimensions();
  const reduced = useReducedMotion();
  const [at] = useState(() => new Animated.Value(0));
  const moves = animationType !== 'none';
  // It stays drawn while it leaves.
  const [drawn, setDrawn] = useState(visible);
  if (visible && !drawn) setDrawn(true);
  if (!visible && !moves && drawn) setDrawn(false);
  useEffect(() => {
    if (!moves) return undefined;
    const run = Animated.timing(at, {
      toValue: visible ? 1 : 0,
      duration: reduced ? 0 : MS[visible ? 'enter' : 'exit'],
      easing: CURVE[visible ? 'enter' : 'exit'],
      useNativeDriver: true,
    });
    run.start(({ finished }) => {
      if (finished && !visible) setDrawn(false);
    });
    return () => run.stop();
  }, [visible, moves, reduced, at]);
  const shown = useEffectEvent(() => onShow?.());
  useEffect(() => {
    if (!visible) return undefined;
    const frame = requestAnimationFrame(() => shown());
    return () => cancelAnimationFrame(frame);
  }, [visible]);
  if (!drawn) return null;
  const rise = at.interpolate({ inputRange: [0, 1], outputRange: [height, 0] });
  const look = {
    none: null,
    fade: { opacity: at },
    slide: { transform: [{ translateY: rise }] },
  }[animationType];
  return (
    <FullWindowOverlay>
      <Animated.View
        style={[s.fill, !transparent && s.solid, look]}
        onAccessibilityEscape={onRequestClose}
      >
        {children}
      </Animated.View>
    </FullWindowOverlay>
  );
}

// Android has any number of them, each over the whole app: the notices come along in the top
// one.
function AndroidWindow({ children, ...window }: Props): ReactElement {
  const notices = useNoticesIn(window.visible);
  return (
    <Modal {...window} statusBarTranslucent navigationBarTranslucent>
      {children}
      <View pointerEvents="box-none" style={s.notices}>
        {notices}
      </View>
    </Modal>
  );
}

// A window of its own over the app, drawn edge to edge.
export function Window(props: Props): ReactElement {
  return Platform.OS === 'ios' ? <IosWindow {...props} /> : <AndroidWindow {...props} />;
}
