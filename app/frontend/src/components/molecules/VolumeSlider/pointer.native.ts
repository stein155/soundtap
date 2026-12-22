// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's side of pointer.ts: as on a touch screen, only the knob drags, by how far the
// finger moves; the bar leaves its touches to the swipe around it. A screen reader steps it.
import { useLayoutEffect, useRef, useState, type ComponentRef, type RefObject } from 'react';
import {
  PanResponder,
  type AccessibilityActionEvent,
  type GestureResponderHandlers,
  type LayoutChangeEvent,
  type View,
} from 'react-native';

export const clamp = (v: number): number => Math.max(0, Math.min(100, Math.round(v)));
export const coarse = true;

export interface VolumePointer {
  dragging: boolean;
  track: {
    ref: RefObject<ComponentRef<typeof View> | null>;
    onLayout: (e: LayoutChangeEvent) => void;
  };
  thumb: GestureResponderHandlers & {
    accessibilityActions: { name: 'increment' | 'decrement' }[];
    onAccessibilityAction: (e: AccessibilityActionEvent) => void;
  };
}

export function useVolumePointer(value: number, onChange: (v: number) => void): VolumePointer {
  const track = useRef<ComponentRef<typeof View> | null>(null);
  const [dragging, setDragging] = useState(false);
  // The responder is made once (it keeps the gesture's state); it reads the latest value and
  // callback from here.
  const latest = useRef({ value, onChange });
  useLayoutEffect(() => {
    latest.current = { value, onChange };
  });
  const width = useRef(0);
  const from = useRef(value);
  // eslint-disable-next-line react-hooks/refs -- PanResponder.create only keeps the handlers; they read the refs during a gesture, never in render
  const [responder] = useState(() =>
    PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: () => {
        from.current = latest.current.value;
        setDragging(true);
      },
      onPanResponderMove: (_e, g) => {
        if (width.current > 0)
          latest.current.onChange(clamp(from.current + (g.dx / width.current) * 100));
      },
      onPanResponderRelease: () => setDragging(false),
      onPanResponderTerminate: () => setDragging(false),
    })
  );
  return {
    dragging,
    track: {
      ref: track,
      onLayout: (e) => {
        width.current = e.nativeEvent.layout.width;
      },
    },
    thumb: {
      ...responder.panHandlers,
      accessibilityActions: [{ name: 'increment' }, { name: 'decrement' }],
      onAccessibilityAction: (e) => {
        const step = e.nativeEvent.actionName === 'increment' ? 1 : -1;
        onChange(clamp(value + step));
      },
    },
  };
}
