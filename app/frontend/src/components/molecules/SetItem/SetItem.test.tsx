// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/react';
import { SetItem, SetSwitch } from '.';

describe('SetSwitch', () => {
  it('toggles on a press and on Space, and not while disabled', () => {
    const onToggle = vi.fn();
    const { getByRole, rerender } = render(
      <SetSwitch label="Wake up" on={false} onToggle={onToggle} />
    );
    const row = getByRole('switch', { name: /Wake up/u });
    expect(row).toHaveAttribute('aria-checked', 'false');
    fireEvent.click(row);
    fireEvent.keyDown(row, { key: ' ' });
    fireEvent.keyUp(row, { key: ' ' });
    expect(onToggle).toHaveBeenCalledTimes(2);
    rerender(<SetSwitch label="Wake up" on disabled onToggle={onToggle} />);
    expect(row).toHaveAttribute('aria-checked', 'true');
    fireEvent.keyDown(row, { key: ' ' });
    fireEvent.keyUp(row, { key: ' ' });
    expect(onToggle).toHaveBeenCalledTimes(2);
  });
});

describe('SetItem', () => {
  it('opens its page on a press', () => {
    const onPress = vi.fn();
    const { getByRole } = render(<SetItem label="Sound" meta="Normal" onPress={onPress} />);
    fireEvent.click(getByRole('button', { name: /Sound/u }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });
});
