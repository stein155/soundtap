// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, it, expect, vi } from 'vitest';
import { act, render } from '@testing-library/react';
import { WashedBlur } from './index';

vi.mock('../../../lib/artColor', () => ({ artColor: vi.fn(async () => [200, 100, 0]) }));

const bar = () => document.querySelector('meta[name="theme-color"]')?.getAttribute('content');

describe('WashedBlur', () => {
  afterEach(() => document.querySelector('meta[name="theme-color"]')?.remove());

  // Spotify, then standby or an input: no picture, so no colour of the one before.
  it('leaves the colour of the picture before once there is none', async () => {
    const meta = document.createElement('meta');
    meta.setAttribute('name', 'theme-color');
    document.head.append(meta);
    const { rerender } = render(<WashedBlur src="/cover.jpg" />);
    await act(async () => undefined);
    expect(bar()).toBe('#6e3700');
    rerender(<WashedBlur src={null} />);
    await act(async () => undefined);
    expect(bar()).toBe('#000000');
  });
});
