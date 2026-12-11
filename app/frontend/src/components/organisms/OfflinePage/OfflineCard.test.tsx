// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { fireEvent } from '@testing-library/react';
import { renderWithI18n } from '../../../test/render';
import { OfflineCard } from '.';

const reload = vi.hoisted(() => vi.fn());
vi.mock('../../../ui/reload', () => ({ reload }));

describe('OfflineCard', () => {
  const since = new Date(2026, 11, 11, 8, 12).getTime();

  it('names the speaker, takes the focus and offers a try and another speaker', () => {
    const onOther = vi.fn();
    const { getByRole } = renderWithI18n(
      <OfflineCard name="Kitchen" since={since} onClose={vi.fn()} onOther={onOther} />
    );
    const card = getByRole('alertdialog', { name: 'Kitchen is not responding' });
    expect(document.activeElement).toBe(card);
    expect(getByRole('heading', { name: 'Kitchen is not responding' })).toBeTruthy();
    expect(card.textContent).toContain('8:12');
    fireEvent.click(getByRole('button', { name: 'Try again' }));
    expect(reload).toHaveBeenCalledTimes(1);
    fireEvent.click(getByRole('button', { name: 'Choose another speaker' }));
    expect(onOther).toHaveBeenCalledTimes(1);
  });

  it('leaves the banner to it on Escape', () => {
    const onClose = vi.fn();
    renderWithI18n(
      <OfflineCard name="Kitchen" since={since} onClose={onClose} onOther={vi.fn()} />
    );
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
