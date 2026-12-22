// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of useSliderPointer.ts, with the same feel: a finger only drags when it
// moves sideways (a vertical swipe stays the sheet's scroll), and a tap nudges the value
// towards the finger instead of jumping there. A screen reader steps it with swipes.
import { useLayoutEffect, useRef, useState, type ComponentRef, type RefObject } from 'react';
import {
  PanResponder,
  type AccessibilityActionEvent,
  type GestureResponderHandlers,
  type LayoutChangeEvent,
  type View,
} from 'react-native';

export const clamp = (v: number, lo: number, hi: number): number => Math.max(lo, Math.min(hi, v));
const DRAG_SLOP = 6;
const TAP_STEP = 10;

export interface Range {
  value: number;
  min: number;
  max: number;
  step: number;
  onChange: (value: number) => void;
}

export interface SliderPointer {
  active: boolean;
  props: GestureResponderHandlers & {
    ref: RefObject<ComponentRef<typeof View> | null>;
    onLayout: (e: LayoutChangeEvent) => void;
    accessibilityActions: { name: 'increment' | 'decrement' }[];
    onAccessibilityAction: (e: AccessibilityActionEvent) => void;
  };
}

export function useSliderPointer(range: Range): SliderPointer {
  const track = useRef<ComponentRef<typeof View> | null>(null);
  const [active, setActive] = useState(false);
  // The responder below is made once (it keeps the gesture's state); it reads the latest
  // range from here.
  const latest = useRef(range);
  useLayoutEffect(() => {
    latest.current = range;
  });
  // Where the track is on screen, measured again at every touch (a sheet may have moved).
  const box = useRef({ x: 0, width: 0 });
  const measure = (): void => {
    track.current?.measureInWindow((x, _y, width) => {
      box.current = { x, width };
    });
  };
  const valueAt = (screenX: number): number | null => {
    const { min, max } = latest.current;
    const { x, width } = box.current;
    if (width === 0) return null;
    const ratio = clamp((screenX - x) / width, 0, 1);
    return clamp(Math.round(min + ratio * Math.max(1, max - min)), min, max);
  };
  const dragging = useRef(false);

  // eslint-disable-next-line react-hooks/refs -- PanResponder.create only keeps the handlers; they read the refs during a gesture, never in render
  const [responder] = useState(() =>
    PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onMoveShouldSetPanResponder: (_e, g) =>
        Math.abs(g.dx) > DRAG_SLOP && Math.abs(g.dx) > Math.abs(g.dy),
      onPanResponderGrant: () => {
        dragging.current = false;
        measure();
        setActive(true);
      },
      onPanResponderMove: (_e, g) => {
        if (!dragging.current) {
          if (Math.abs(g.dx) <= DRAG_SLOP) return;
          dragging.current = true;
        }
        const next = valueAt(g.moveX);
        if (next !== null) latest.current.onChange(next);
      },
      onPanResponderRelease: (_e, g) => {
        setActive(false);
        if (dragging.current) return;
        const { value, min, max, onChange } = latest.current;
        const target = valueAt(g.x0);
        if (target !== null)
          onChange(clamp(value + clamp(target - value, -TAP_STEP, TAP_STEP), min, max));
      },
      onPanResponderTerminate: () => {
        setActive(false);
      },
    })
  );

  return {
    active,
    props: {
      ...responder.panHandlers,
      ref: track,
      onLayout: measure,
      accessibilityActions: [{ name: 'increment' }, { name: 'decrement' }],
      onAccessibilityAction: (e) => {
        const { value, min, max, step, onChange } = range;
        const delta = e.nativeEvent.actionName === 'increment' ? step : -step;
        onChange(clamp(value + delta, min, max));
      },
    },
  };
}
