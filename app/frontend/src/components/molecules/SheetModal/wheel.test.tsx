// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import type { ReactElement } from 'react';
import { SheetModal } from '.';
import type { SheetVariant } from './variant';

// Two fingers on a trackpad, which a browser reports as a wheel (wheel.ts). Down with the
// fingers is a wheel up.
beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

let clock = 0;
function wheel(on: Element, deltaX: number, deltaY: number, more: object = {}): boolean {
  clock += 16;
  const e = new WheelEvent('wheel', { deltaX, deltaY, bubbles: true, cancelable: true });
  Object.defineProperties(e, {
    timeStamp: { value: clock },
    ...Object.fromEntries(Object.entries(more).map(([k, value]) => [k, { value }])),
  });
  act(() => {
    on.dispatchEvent(e);
  });
  return e.defaultPrevented;
}
const times = (n: number, on: Element, by: [x: number, y: number], more?: object): void => {
  for (let i = 0; i < n; i += 1) wheel(on, ...by, more);
};
// The fingers rest: what comes next is another swipe.
const rest = (): void => {
  clock += 1000;
  act(() => {
    vi.advanceTimersByTime(1000);
  });
};

const layer = (
  onClose: () => void,
  variant: SheetVariant = 'sheet',
  text = 'Body'
): ReactElement => (
  <SheetModal open onClose={onClose} label={text} variant={variant}>
    <p>{text}</p>
  </SheetModal>
);

describe('a swipe on a trackpad', () => {
  beforeEach(rest);

  it('pulls a sheet down and closes it once, however long it glides on', () => {
    const onClose = vi.fn();
    render(layer(onClose));
    const body = screen.getByText('Body');
    times(8, body, [0, -10]);
    expect(onClose).not.toHaveBeenCalled();
    times(30, body, [0, -10]);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('leaves a short one, one across and one up alone', () => {
    const onClose = vi.fn();
    render(layer(onClose));
    const body = screen.getByText('Body');
    times(5, body, [0, -10]);
    rest();
    times(5, body, [0, -10]);
    rest();
    times(30, body, [10, -2]);
    rest();
    times(30, body, [0, 10]);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('closes the drawer to the left, and keeps the browser from going back a page', () => {
    const onClose = vi.fn();
    render(layer(onClose, 'drawer'));
    const body = screen.getByText('Body');
    times(30, body, [0, -10]);
    expect(onClose).not.toHaveBeenCalled();
    rest();
    expect(wheel(body, 10, 0)).toBe(true);
    times(30, body, [10, 0]);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('scrolls a list back to its top before it pulls', () => {
    const onClose = vi.fn();
    render(layer(onClose));
    const body = screen.getByText('Body');
    body.scrollTop = 40;
    wheel(body, 0, -10);
    body.scrollTop = 0;
    times(30, body, [0, -10]);
    expect(onClose).not.toHaveBeenCalled();
    rest();
    times(30, body, [0, -10]);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('is not a turn of a mouse’s wheel, nor a pinch', () => {
    const onClose = vi.fn();
    render(layer(onClose));
    const body = screen.getByText('Body');
    times(5, body, [0, -100], { wheelDeltaY: 120 });
    rest();
    times(5, body, [0, -3], { deltaMode: WheelEvent.DOM_DELTA_LINE });
    rest();
    times(30, body, [0, -10], { ctrlKey: true });
    expect(onClose).not.toHaveBeenCalled();
    rest();
    // A trackpad's own, which a browser gives as three times the distance.
    times(5, body, [0, -40], { wheelDeltaY: 120 });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('does not close the layer under the one it closed', () => {
    const under = vi.fn();
    const over = vi.fn();
    render(layer(under, 'sheet', 'Under'));
    const top = render(layer(over, 'sheet', 'Over'));
    times(12, screen.getByText('Over'), [0, -10]);
    expect(over).toHaveBeenCalledTimes(1);
    top.unmount();
    times(30, screen.getByText('Under'), [0, -10]);
    expect(under).not.toHaveBeenCalled();
    rest();
    times(30, screen.getByText('Under'), [0, -10]);
    expect(under).toHaveBeenCalledTimes(1);
  });
});
