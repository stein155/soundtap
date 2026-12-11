// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { render } from '@testing-library/react';
import { useEffect } from 'react';
import { useScrollMemory, type Scroller } from './useScrollMemory';

interface Handles {
  scrolled: (y: number) => void;
  grown: () => void;
}

const scroller: Scroller = { scrollTo: vi.fn() };

function List({ at, expose }: { readonly at: string; readonly expose: (h: Handles) => void }) {
  const { ref, onScroll, onContentSizeChange } = useScrollMemory(at);
  useEffect(() => {
    ref(scroller);
    expose({
      scrolled: (y) => onScroll({ nativeEvent: { contentOffset: { y } } }),
      grown: () => onContentSizeChange(0, 0),
    });
  }, [ref, expose, onScroll, onContentSizeChange]);
  return null;
}

const last = () => vi.mocked(scroller.scrollTo).mock.lastCall?.[0];

function mount(at: string) {
  const h: Handles = { scrolled: () => undefined, grown: () => undefined };
  const expose = (got: Handles) => Object.assign(h, got);
  const view = render(<List at={at} expose={expose} />);
  return { h, go: (to: string) => view.rerender(<List at={to} expose={expose} />) };
}

// Back lands where you were; a new level starts at the top.
describe('useScrollMemory', () => {
  it('keeps a scroll position per key', () => {
    const { h, go } = mount('root');
    h.scrolled(600);
    go('root>jazz');
    expect(last()).toEqual({ y: 0, animated: false });
    go('root');
    expect(last()).toEqual({ y: 600, animated: false });
  });

  it('tries again as the rows of a level come in', () => {
    const { h, go } = mount('a');
    h.scrolled(400);
    go('b');
    go('a');
    vi.mocked(scroller.scrollTo).mockClear();
    h.grown();
    expect(last()).toEqual({ y: 400, animated: false });
    h.scrolled(400);
    vi.mocked(scroller.scrollTo).mockClear();
    h.grown();
    expect(scroller.scrollTo).not.toHaveBeenCalled();
  });
});
