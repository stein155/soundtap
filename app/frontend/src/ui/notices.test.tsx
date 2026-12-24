// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { render, screen } from '@testing-library/react';
import type { ReactElement } from 'react';
import { describe, expect, it } from 'vitest';
import { useNoticesIn, useNoticesOut } from './notices';

function Page(): ReactElement {
  return <div data-testid="page">{useNoticesOut('saved') ? null : 'saved'}</div>;
}
function Window({ id, open = true }: { readonly id: string; readonly open?: boolean }) {
  return <div data-testid={id}>{useNoticesIn(open)}</div>;
}
const where = () =>
  ['page', 'one', 'two'].filter((id) => screen.queryByTestId(id)?.textContent === 'saved');

describe('the notices of the Android app', () => {
  it('show in the window on top, and on the page once none is open', () => {
    const { rerender } = render(<Page />);
    expect(where()).toEqual(['page']);
    const at = (one: boolean, two: boolean) => (
      <>
        <Page />
        <Window id="one" open={one} />
        <Window id="two" open={two} />
      </>
    );
    rerender(at(true, false));
    expect(where()).toEqual(['one']);
    rerender(at(true, true));
    expect(where()).toEqual(['two']);
    rerender(at(true, false));
    expect(where()).toEqual(['one']);
    rerender(at(false, false));
    expect(where()).toEqual(['page']);
  });

  it('go when what shows them goes', () => {
    const { rerender } = render(
      <>
        <Page />
        <Window id="one" />
      </>
    );
    rerender(<Window id="one" />);
    expect(where()).toEqual([]);
  });
});
