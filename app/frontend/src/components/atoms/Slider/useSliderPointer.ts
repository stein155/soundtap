// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useRef, useState } from 'react';
import type * as React from 'react';

export const clamp = (v: number, lo: number, hi: number): number => Math.max(lo, Math.min(hi, v));
// How far a finger moves before it counts as a drag, and how far one tap moves the value.
const DRAG_SLOP = 6;
const TAP_STEP = 10;

export interface Range {
  value: number;
  min: number;
  max: number;
  // Arrow-key step.
  step: number;
  onChange: (value: number) => void;
}

type PointerHandler = (e: React.PointerEvent<HTMLElement>) => void;

export interface SliderPointer {
  // Held down: the thumb grows, as it did on :active.
  active: boolean;
  // What the track takes: on the web its element and its pointer and key handlers;
  // useSliderPointer.native.ts gives the app's.
  props: {
    ref: React.RefObject<HTMLElement | null>;
    focusable: true;
    onPointerDown: PointerHandler;
    onPointerMove: PointerHandler;
    onPointerUp: PointerHandler;
    onPointerCancel: () => void;
    onKeyDown: (e: React.KeyboardEvent) => void;
  };
}

// What a key moves the value by: a step for an arrow, a tenth of the range in whole steps
// for PageUp and PageDown; undefined for any other key.
function keyDelta(key: string, step: number, span: number): number | undefined {
  const page = Math.max(step, Math.round(span / 10 / step) * step);
  const moves: Record<string, number> = {
    ArrowRight: step,
    ArrowUp: step,
    ArrowLeft: -step,
    ArrowDown: -step,
    PageUp: page,
    PageDown: -page,
  };
  return moves[key];
}

// The slider's pointer and key handling: arrow keys, PageUp/PageDown and Home/End, a mouse drag
// anywhere on the track (captured, so it keeps tracking outside the element), and a finger that
// only drags when it moves sideways.
export function useSliderPointer({ value, min, max, step, onChange }: Range): SliderPointer {
  const track = useRef<HTMLElement | null>(null);
  const [active, setActive] = useState(false);
  const span = Math.max(1, max - min);

  const valueAt = (clientX: number) => {
    const box = track.current?.getBoundingClientRect();
    if (box === undefined || box.width === 0 || Number.isNaN(box.width)) return null;
    const ratio = clamp((clientX - box.left) / box.width, 0, 1);
    return clamp(Math.round(min + ratio * span), min, max);
  };
  const seek = (clientX: number) => {
    const next = valueAt(clientX);
    if (next !== null) onChange(next);
  };

  // A finger is not a mouse: on a touch screen the slider only follows a drag that
  // is clearly sideways, so a swipe that happens to start on it still scrolls the sheet,
  // and a tap nudges the level towards the finger instead of jumping there (a tap at the
  // far end of a volume slider used to go from 30 straight to 90).
  const touch = useRef<{ id: number; x: number; y: number; dragging: boolean } | null>(null);
  const onPointerDown: PointerHandler = (e) => {
    setActive(true);
    if (e.pointerType === 'touch' || e.pointerType === 'pen') {
      touch.current = { id: e.pointerId, x: e.clientX, y: e.clientY, dragging: false };
      return;
    }
    // jsdom before 31.3 had no pointer capture.
    if ('setPointerCapture' in e.currentTarget) e.currentTarget.setPointerCapture(e.pointerId);
    seek(e.clientX);
  };
  const onPointerMove: PointerHandler = (e) => {
    const t = touch.current;
    if (t?.id === e.pointerId) {
      if (!t.dragging) {
        const dx = Math.abs(e.clientX - t.x);
        const dy = Math.abs(e.clientY - t.y);
        if (dy > DRAG_SLOP && dy >= dx) {
          touch.current = null; // a scroll: leave it to the page
          return;
        }
        if (dx <= DRAG_SLOP) return;
        t.dragging = true;
        if ('setPointerCapture' in e.currentTarget) e.currentTarget.setPointerCapture(e.pointerId);
      }
      seek(e.clientX);
      return;
    }
    if ('hasPointerCapture' in e.currentTarget && e.currentTarget.hasPointerCapture(e.pointerId))
      seek(e.clientX);
  };
  const onPointerUp: PointerHandler = (e) => {
    setActive(false);
    const t = touch.current;
    touch.current = null;
    if (t?.id !== e.pointerId || t.dragging) return;
    const target = valueAt(e.clientX);
    if (target !== null)
      onChange(clamp(value + clamp(target - value, -TAP_STEP, TAP_STEP), min, max));
  };
  const onPointerCancel = () => {
    setActive(false);
    touch.current = null;
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    const delta = keyDelta(e.key, step, max - min);
    const jump = { Home: min, End: max }[e.key];
    if (delta === undefined && jump === undefined) return;
    e.preventDefault();
    onChange(jump ?? clamp(value + (delta ?? 0), min, max));
  };

  return {
    active,
    props: {
      ref: track,
      focusable: true,
      onPointerDown,
      onPointerMove,
      onPointerUp,
      onPointerCancel,
      onKeyDown,
    },
  };
}
