// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/react';
import { Stepper } from '.';

describe('Stepper', () => {
  it('steps the value and stops at the ends of the range', () => {
    const onChange = vi.fn();
    const { getByRole, rerender } = render(
      <Stepper value={50} onChange={onChange} label="Volume" />
    );
    fireEvent.click(getByRole('button', { name: 'Volume +' }));
    expect(onChange).toHaveBeenLastCalledWith(55);
    fireEvent.click(getByRole('button', { name: 'Volume −' }));
    expect(onChange).toHaveBeenLastCalledWith(45);
    rerender(<Stepper value={98} onChange={onChange} label="Volume" />);
    fireEvent.click(getByRole('button', { name: 'Volume +' }));
    expect(onChange).toHaveBeenLastCalledWith(100);
  });
});
