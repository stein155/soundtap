// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The volume slider's pointer and keys, as the web UI's slider took them: a mouse sets the
// level where it presses the bar and drags from there; the knob drags by how far it moves.
// On a touch screen only the knob drags: the bar spans the whole card, so a sideways swipe
// to the next speaker (or down, to close a sheet) that begins on it must stay a swipe.
import { useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react';

export const clamp = (v: number): number => Math.max(0, Math.min(100, Math.round(v)));

// A finger, not a mouse: the bar lets its touches through.
export const coarse =
  typeof window !== 'undefined' &&
  typeof window.matchMedia === 'function' &&
  window.matchMedia('(pointer: coarse)').matches;

type Handler = (e: PointerEvent<HTMLElement>) => void;

export interface VolumePointer {
  dragging: boolean;
  track: {
    ref: RefObject<HTMLElement | null>;
    onPointerDown?: Handler;
    onPointerMove?: Handler;
    onPointerUp?: Handler;
    onPointerCancel?: () => void;
  };
  thumb: {
    onPointerDown: Handler;
    onPointerMove: Handler;
    onPointerUp: Handler;
    onPointerCancel: () => void;
    onKeyDown: (e: KeyboardEvent) => void;
    onLayout?: undefined;
  };
}

const capture = (e: PointerEvent<HTMLElement>): void => {
  // jsdom has no pointer capture.
  if ('setPointerCapture' in e.currentTarget) e.currentTarget.setPointerCapture(e.pointerId);
};

export function useVolumePointer(value: number, onChange: (v: number) => void): VolumePointer {
  const track = useRef<HTMLElement | null>(null);
  const [dragging, setDragging] = useState(false);
  const drag = useRef<{ id: number; x: number; from: number } | null>(null);
  const box = () => track.current?.getBoundingClientRect();
  const at = (clientX: number) => {
    const b = box();
    if (!b || !(b.width > 0)) return null;
    return clamp(((clientX - b.left) / b.width) * 100);
  };
  const end = () => {
    drag.current = null;
    setDragging(false);
  };
  const follow: Handler = (e) => {
    const d = drag.current;
    if (d?.id !== e.pointerId) return;
    const width = box()?.width ?? 0;
    if (width > 0) onChange(clamp(d.from + ((e.clientX - d.x) / width) * 100));
  };
  const onTrackDown: Handler = (e) => {
    const next = at(e.clientX);
    if (next === null) return;
    capture(e);
    drag.current = { id: e.pointerId, x: e.clientX, from: next };
    setDragging(true);
    onChange(next);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    const step = {
      ArrowRight: 1,
      ArrowUp: 1,
      ArrowLeft: -1,
      ArrowDown: -1,
      PageUp: 10,
      PageDown: -10,
    }[e.key];
    const jump = { Home: 0, End: 100 }[e.key];
    if (step === undefined && jump === undefined) return;
    e.preventDefault();
    onChange(jump ?? clamp(value + (step ?? 0)));
  };
  return {
    dragging,
    track: coarse
      ? { ref: track }
      : {
          ref: track,
          onPointerDown: onTrackDown,
          onPointerMove: follow,
          onPointerUp: end,
          onPointerCancel: end,
        },
    thumb: {
      onPointerDown: (e) => {
        e.stopPropagation();
        capture(e);
        drag.current = { id: e.pointerId, x: e.clientX, from: value };
        setDragging(true);
      },
      onPointerMove: (e) => {
        e.stopPropagation();
        follow(e);
      },
      onPointerUp: (e) => {
        e.stopPropagation();
        end();
      },
      onPointerCancel: end,
      onKeyDown,
    },
  };
}
