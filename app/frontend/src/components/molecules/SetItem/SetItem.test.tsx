// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/react';
import { ChoiceList } from '../ChoiceList';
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

  // A row cut its label off: beside a value at 70% of the row ("Maximale Lautstär…" next to
  // "60", "Suurin äänenvo…"), alone at the row's end ("Πληροφορίες για το SoundT…").
  it.each([
    ['beside a value', 'Maximale Lautstärke', '60'],
    ['alone', 'Presets und Einstellungen löschen', undefined],
  ])('lets its label wrap %s, not cut it off', (_, label, meta) => {
    const { getByText } = render(<SetItem label={label} meta={meta} onPress={vi.fn()} />);
    const style = getComputedStyle(getByText(label));
    expect(style.whiteSpace).not.toBe('nowrap');
    expect(style.maxWidth).not.toBe('70%');
  });
});

describe('ChoiceList', () => {
  // A choice (a network's name) shares the row's label style but stays on one line.
  it('keeps a choice on one line', () => {
    const { getByText } = render(
      <ChoiceList
        label="Network"
        value="a"
        options={[{ value: 'a', label: 'Een heel lang netwerk op de bovenverdieping' }]}
        onChange={vi.fn()}
      />
    );
    expect(getComputedStyle(getByText(/Een heel lang/u)).whiteSpace).toBe('nowrap');
  });
});
