// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from './App';

vi.mock('./lib/api');
// An error outside the pages' own Crash: in the bars the app draws around them.
vi.mock('./shell/SystemBars', () => ({
  SystemBars: () => {
    throw new Error('bad bars');
  },
}));

describe('App', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('shows the crash page, not a blank one, when something outside the pages breaks', async () => {
    vi.spyOn(console, 'error').mockReturnValue(undefined);
    // With less motion asked for, the launch screen goes at once.
    vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({
      matches: query.includes('reduce'),
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: () => false,
    }));
    document.body.innerHTML = '<div id="launch"></div>';
    render(<App />);
    expect(await screen.findByRole('heading', { name: 'Something went wrong' })).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toContain('bad bars');
    expect(screen.getByRole('button', { name: 'Reload now' })).toBeTruthy();
    expect(document.getElementById('launch')).toBeNull();
  });
});
