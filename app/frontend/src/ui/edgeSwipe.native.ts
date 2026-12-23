// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState } from 'react';
import {
  PanResponder,
  Platform,
  type GestureResponderHandlers,
  type PanResponderGestureState,
} from 'react-native';
import { escapeTop } from '../hooks/useEscape';
import type { EdgeMenu } from './edgeMenu';

// How near the left edge (px) the finger must come down, and how far it must go for the swipe
// to count: at once when it gets there, or sooner when it is let go with speed (px/ms).
const EDGE = 24;
const FAR = 48;
const FLICK = { far: 20, speed: 0.3 };

// Android has a back gesture of its own, from both edges (useEscape.native.ts).
export const fromEdge = (x: number): boolean => Platform.OS === 'ios' && x <= EDGE;

// To the right, clearly more than up or down, so a list still scrolls from the edge.
const sideways = (g: PanResponderGestureState): boolean => g.dx > 8 && g.dx > 2 * Math.abs(g.dy);

// The iPhone's way back: a swipe from the left edge does what Android's back does, one level
// at a time, and opens the menu once there is nothing left to go back to. It is asked before
// what lies under the finger, on the page and on every layer over it.
export function useEdgeSwipe(menu: EdgeMenu | undefined): GestureResponderHandlers {
  const now = useRef(menu);
  useEffect(() => {
    now.current = menu;
  }, [menu]);
  // eslint-disable-next-line react-hooks/refs -- PanResponder.create only keeps the handlers; they read the ref during a gesture, never in render
  const [pan] = useState(() => {
    let done = false;
    const go = (): void => {
      if (done) return;
      done = true;
      if (!escapeTop()) now.current?.show();
    };
    return PanResponder.create({
      onMoveShouldSetPanResponderCapture: (_e, g) =>
        g.numberActiveTouches === 1 &&
        // Where the finger came down: x0 is only known once the touch is taken.
        fromEdge(g.moveX - g.dx) &&
        sideways(g) &&
        // The menu itself lies at this edge, and closes the other way.
        now.current?.open !== true,
      onPanResponderGrant: () => {
        done = false;
      },
      onPanResponderTerminationRequest: () => false,
      onPanResponderMove: (_e, g) => {
        if (g.dx > FAR) go();
      },
      onPanResponderRelease: (_e, g) => {
        if (g.dx > FLICK.far && g.vx > FLICK.speed) go();
      },
    });
  });
  return pan.panHandlers;
}
