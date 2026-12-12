// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { VolumeSlider } from '.';

// A touch screen: pointer.ts reads this once, when it loads.
vi.hoisted(() => {
  window.matchMedia = (query) => ({
    matches: query === '(pointer: coarse)',
    media: query,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: () => false,
  });
});

// The bar 200 px wide from the left edge: 2 px a step.
function bar(value: number) {
  const onChange = vi.fn();
  render(<VolumeSlider label="Volume" value={value} onChange={onChange} />);
  const track = screen.getByTestId('volume-track');
  track.getBoundingClientRect = () => DOMRect.fromRect({ x: 0, y: 0, width: 200, height: 44 });
  return { track, onChange };
}

const touch = { pointerId: 1, pointerType: 'touch', clientY: 20 };

describe('VolumeSlider on a touch screen', () => {
  it('nudges the level towards a tap on the bar, at most 10', () => {
    const { track, onChange } = bar(30);
    fireEvent.pointerDown(track, { ...touch, clientX: 190 });
    fireEvent.pointerUp(track, { ...touch, clientX: 190 });
    expect(onChange).toHaveBeenCalledWith(40);
  });

  it('goes no further than where the tap was', () => {
    const { track, onChange } = bar(30);
    fireEvent.pointerDown(track, { ...touch, clientX: 50 });
    fireEvent.pointerUp(track, { ...touch, clientX: 50 });
    expect(onChange).toHaveBeenCalledWith(25);
  });

  it('leaves a swipe that starts on the bar to the page', () => {
    const { track, onChange } = bar(30);
    fireEvent.pointerDown(track, { ...touch, clientX: 190 });
    fireEvent.pointerMove(track, { ...touch, clientX: 120 });
    fireEvent.pointerUp(track, { ...touch, clientX: 40 });
    fireEvent.pointerDown(track, { ...touch, clientX: 100 });
    fireEvent.pointerCancel(track, { ...touch, clientX: 100 });
    fireEvent.pointerUp(track, { ...touch, clientX: 100 });
    expect(onChange).not.toHaveBeenCalled();
  });
});
