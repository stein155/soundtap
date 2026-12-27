// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Crash } from './Crash';
import { loadLanguage } from './lib/i18n';

function Broken(): never {
  throw new Error('bad payload');
}

const crash = () =>
  render(
    <Crash>
      <Broken />
    </Crash>
  );

describe('Crash', () => {
  afterEach(() => {
    document.documentElement.lang = '';
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('shows a reload and a diagnostics button instead of a blank page', () => {
    vi.spyOn(console, 'error').mockReturnValue(undefined);
    crash();
    expect(screen.getByRole('heading', { name: 'Something went wrong' })).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toContain('bad payload');
    expect(screen.getByRole('button', { name: 'Diagnostics' })).toBeEnabled();
  });

  it('explains the speaker confirmation and displays a readable refusal', async () => {
    vi.spyOn(console, 'error').mockReturnValue(undefined);
    const pending: { respond?: (response: Response) => void } = {};
    const response = new Promise<Response>((resolve) => {
      pending.respond = resolve;
    });
    const fetch = vi.fn().mockReturnValue(response);
    vi.stubGlobal('fetch', fetch);
    crash();
    const button = screen.getByRole('button', { name: 'Diagnostics' });
    fireEvent.click(button);
    expect(fetch).toHaveBeenCalledWith('/api/debug?download=1', expect.anything());
    expect(button).toBeDisabled();
    expect(screen.getByRole('status')).toHaveTextContent(/for two seconds/u);

    pending.respond?.(new Response('{"code":"not_confirmed"}', { status: 403 }));
    expect(await screen.findByText(/nobody held a button/u)).toBeInTheDocument();
    expect(button).toBeEnabled();
  });

  // iOS saves a file only from a tap, and the page on http has no share sheet.
  it('offers Save as a link to the zip on an iPhone', async () => {
    vi.spyOn(console, 'error').mockReturnValue(undefined);
    vi.stubGlobal('navigator', {
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X)',
      maxTouchPoints: 5,
    });
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response('zip', {
          headers: { 'Content-Disposition': 'attachment; filename="soundtap-support-1.zip"' },
        })
      )
    );
    URL.createObjectURL = vi.fn().mockReturnValue('blob:support');
    crash();
    fireEvent.click(screen.getByRole('button', { name: 'Diagnostics' }));
    const save = await screen.findByRole('link', { name: 'Save' });
    expect(save).toHaveAttribute('href', 'blob:support');
    expect(save).toHaveAttribute('download', 'soundtap-support-1.zip');
  });

  it('reloads the page when asked', () => {
    vi.spyOn(console, 'error').mockReturnValue(undefined);
    const reload = vi.fn();
    vi.spyOn(window, 'location', 'get').mockReturnValue({ ...window.location, reload });
    crash();
    fireEvent.click(screen.getByRole('button', { name: 'Reload now' }));
    expect(reload).toHaveBeenCalled();
  });

  it('speaks the language the page was shown in', async () => {
    vi.spyOn(console, 'error').mockReturnValue(undefined);
    await loadLanguage('nl');
    document.documentElement.lang = 'nl';
    crash();
    expect(screen.getByRole('heading', { name: 'Er ging iets mis' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Nu herladen' })).toBeTruthy();
  });

  it('falls back to English when the page’s language never arrived', () => {
    vi.spyOn(console, 'error').mockReturnValue(undefined);
    document.documentElement.lang = 'ko';
    crash();
    expect(screen.getByRole('heading', { name: 'Something went wrong' })).toBeTruthy();
  });
});
