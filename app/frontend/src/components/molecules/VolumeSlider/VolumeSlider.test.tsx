// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { VolumeSlider } from '.';

describe('VolumeSlider', () => {
  it('shows the exact level sent by the speaker when it is odd', () => {
    render(<VolumeSlider label="Volume" value={37} onChange={vi.fn()} showValue />);
    expect(screen.getByRole('slider', { name: 'Volume' })).toHaveAttribute('aria-valuenow', '37');
    expect(screen.getByText('37')).toBeVisible();
  });
});
