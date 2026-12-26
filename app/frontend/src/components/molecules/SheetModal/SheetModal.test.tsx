// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState } from 'react';
import { describe, it, expect, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useEscape } from '../../../hooks/useEscape';
import { SheetModal } from '.';
import type { PanResponderGestureState } from 'react-native';
import { LayerMotion } from './gesture';

// A finger's path so far, as the responder system reports it.
const gesture = (dx: number, dy: number, vx = 0, vy = 0): PanResponderGestureState => ({
  x0: 0,
  moveX: dx,
  numberActiveTouches: 1,
  dx,
  dy,
  vx,
  vy,
});
const event = null;

function moved(
  variant: 'sheet' | 'full' | 'drawer' | 'page',
  g: PanResponderGestureState
): () => void {
  const onClose = vi.fn();
  const motion = new LayerMotion();
  motion.configure({ variant, size: 600, onClose, onTop: () => true });
  if (motion.handlers.onMoveShouldSetPanResponder(event, g)) {
    motion.handlers.onPanResponderMove(event, g);
    motion.handlers.onPanResponderRelease(event, g);
  }
  return onClose;
}

describe('SheetModal', () => {
  it('closes on a pull down, far or fast enough, not on a short or sideways one', () => {
    expect(moved('full', gesture(0, 20))).not.toHaveBeenCalled();
    expect(moved('full', gesture(200, 10))).not.toHaveBeenCalled();
    expect(moved('full', gesture(0, 60, 0, 0.1))).not.toHaveBeenCalled();
    expect(moved('full', gesture(0, 60, 0, 0.9))).toHaveBeenCalledTimes(1);
    expect(moved('full', gesture(0, 200))).toHaveBeenCalledTimes(1);
  });

  it('closes the drawer on a pull to the left, not down', () => {
    expect(moved('drawer', gesture(0, 200))).not.toHaveBeenCalled();
    expect(moved('drawer', gesture(-200, 0))).toHaveBeenCalledTimes(1);
  });

  it('keeps a pull toward closing from the list under it, from 2 px, only at its top', () => {
    const motion = new LayerMotion();
    motion.configure({ variant: 'sheet', size: 600, onClose: vi.fn(), onTop: () => true });
    expect(motion.pulling(0, 2)).toBe(false);
    expect(motion.pulling(0, 3)).toBe(true);
    expect(motion.pulling(10, 3)).toBe(false);
    motion.report(false);
    expect(motion.pulling(0, 30)).toBe(false);
  });

  it('leaves a pull to the layer over it', () => {
    const motion = new LayerMotion();
    motion.configure({ variant: 'sheet', size: 600, onClose: vi.fn(), onTop: () => false });
    expect(motion.handlers.onMoveShouldSetPanResponderCapture(event, gesture(0, 200))).toBe(false);
    expect(motion.handlers.onStartShouldSetPanResponder()).toBe(false);
  });

  it('names the dim behind it Dismiss, not after the layer', () => {
    render(
      <SheetModal open onClose={vi.fn()} label="Menu" variant="drawer">
        <p>Inside</p>
      </SheetModal>
    );
    // A name on an element without a role is not read out (axe: aria-prohibited-attr).
    expect(screen.getByRole('button', { name: 'Dismiss' })).toBeInTheDocument();
    // The layer alone carries its own name.
    expect(screen.getAllByLabelText('Menu')).toEqual([screen.getByRole('dialog')]);
  });

  it('leaves a page and a dialog to their buttons', () => {
    expect(moved('page', gesture(0, 300))).not.toHaveBeenCalled();
  });

  it('is a modal dialog that hides the page under it from screen readers', () => {
    const page = document.createElement('main');
    document.body.append(page);
    const { unmount } = render(
      <SheetModal open onClose={vi.fn()} label="Presets">
        <button type="button">Preset 1</button>
      </SheetModal>
    );
    expect(screen.getByRole('dialog', { name: 'Presets' })).toBeTruthy();
    expect(page.getAttribute('aria-hidden')).toBe('true');
    unmount();
    expect(page.hasAttribute('aria-hidden')).toBe(false);
    page.remove();
  });

  it('goes once it is closed', () => {
    vi.useFakeTimers();
    const sheet = (open: boolean) => (
      <SheetModal open={open} onClose={vi.fn()} label="Presets">
        <p>Body</p>
      </SheetModal>
    );
    const { rerender } = render(sheet(true));
    act(() => {
      vi.runAllTimers();
    });
    rerender(sheet(false));
    act(() => {
      vi.runAllTimers();
    });
    expect(screen.queryByText('Body')).toBeNull();
    vi.useRealTimers();
  });

  it('closes on the phone back, which then stays in the app', () => {
    const onClose = vi.fn();
    render(
      <SheetModal open onClose={onClose} label="Presets">
        <p>Body</p>
      </SheetModal>
    );
    expect(window.history.state).toEqual({ soundtapOverlay: true });
    window.dispatchEvent(new PopStateEvent('popstate'));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('closes the inner page first when both open together', () => {
    const outer = vi.fn();
    const inner = vi.fn();
    function Inner() {
      useEscape(true, inner);
      return <button type="button">Time</button>;
    }
    const { unmount } = render(
      <SheetModal open onClose={outer} label="Settings">
        <Inner />
      </SheetModal>
    );
    fireEvent.keyDown(screen.getByText('Time'), { key: 'Escape' });
    expect(inner).toHaveBeenCalledTimes(1);
    expect(outer).not.toHaveBeenCalled();
    unmount();
  });

  it('closes one level on Escape with focus inside the top one', () => {
    const outer = vi.fn();
    const inner = vi.fn();
    const stack = (open: boolean) => (
      <SheetModal open onClose={outer} label="Settings">
        <SheetModal open={open} onClose={inner} label="Alarm">
          <button type="button">Time</button>
        </SheetModal>
      </SheetModal>
    );
    // The inner one opens later, as a sub-page does: the stack follows the order of opening.
    const { rerender, unmount } = render(stack(false));
    rerender(stack(true));
    fireEvent.keyDown(screen.getByText('Time'), { key: 'Escape' });
    expect(inner).toHaveBeenCalledTimes(1);
    expect(outer).not.toHaveBeenCalled();
    unmount();
  });

  // A sheet's button can close its sheet and open another, as Group in a speaker's ··· does.
  // That button is gone once the second one closes: the focus goes back to what opened the
  // first sheet, not to the page's body, where a keyboard starts again from the top.
  it('gives the focus back to what opened the sheet whose button opened this one', async () => {
    function Pages() {
      const [first, setFirst] = useState(false);
      const [second, setSecond] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setFirst(true)}>
            Speakers
          </button>
          <SheetModal open={first} onClose={() => setFirst(false)} label="Speakers">
            <button
              type="button"
              onClick={() => {
                setFirst(false);
                setSecond(true);
              }}
            >
              Group
            </button>
          </SheetModal>
          <SheetModal open={second} onClose={() => setSecond(false)} label="Group">
            <button type="button" onClick={() => setSecond(false)}>
              Done
            </button>
          </SheetModal>
        </>
      );
    }
    const { unmount } = render(<Pages />);
    const opener = screen.getByRole('button', { name: 'Speakers' });
    opener.focus();
    fireEvent.click(opener);
    const group = await screen.findByRole('button', { name: 'Group' });
    group.focus();
    fireEvent.click(group);
    fireEvent.click(await screen.findByRole('button', { name: 'Done' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(opener).toHaveFocus();
    unmount();
  });
});
