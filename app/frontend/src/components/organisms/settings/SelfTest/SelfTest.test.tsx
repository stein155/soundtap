// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, it, expect, vi } from 'vitest';
import { act, fireEvent, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../../test/render';
import { loadLanguage, makeT } from '../../../../lib/i18n';
import { LANGS } from '../../../../lib/i18n/langs';
import * as api from '../../../../lib/api';
import type { SelfTest } from '../../../../lib/types';
import { SelfTestNotice } from '.';

vi.mock('../../../../lib/api', () => ({
  getSelfTest: vi.fn(),
  markSelfTestSeen: vi.fn(),
}));

const result = (over: Partial<SelfTest> = {}): SelfTest => ({
  version: '0.1.0-alpha.46',
  at: '2026-12-25T10:03:00Z',
  checks: [
    { id: 'restarts', status: 'ok' },
    { id: 'audio', status: 'ok' },
    { id: 'clock', status: 'ok' },
  ],
  seen: false,
  ...over,
});

describe('SelfTestNotice', () => {
  afterEach(() => vi.resetAllMocks());

  it('shows nothing when the speaker has no self-test', async () => {
    vi.mocked(api.getSelfTest).mockResolvedValue(null);
    const { container } = renderWithI18n(<SelfTestNotice speaker="hall" />);
    await waitFor(() => expect(api.getSelfTest).toHaveBeenCalledWith('hall'));
    expect(container.textContent).toBe('');
  });

  it('says all is well after an update that passed', async () => {
    vi.mocked(api.getSelfTest).mockResolvedValue(result());
    const { findByText } = renderWithI18n(<SelfTestNotice speaker="hall" />);
    expect(await findByText('Update to 0.1.0-alpha.46: all OK.')).toBeTruthy();
  });

  it('says what failed and what to do, and nothing about what passed', async () => {
    vi.mocked(api.getSelfTest).mockResolvedValue(
      result({
        checks: [
          { id: 'network', status: 'fail' },
          { id: 'clock', status: 'fail' },
          { id: 'spotify', status: 'fail' },
          { id: 'audio', status: 'ok' },
        ],
      })
    );
    const { findByText, container } = renderWithI18n(<SelfTestNotice speaker="hall" />);
    expect(await findByText('Update to 0.1.0-alpha.46: not everything works.')).toBeTruthy();
    expect(container.textContent).toContain('not on its Wi-Fi network');
    // Shared with what is wrong (ADR 0157): its words, and what to do.
    expect(container.textContent).toContain('Alarms wait for it');
    expect(container.textContent).toContain('Spotify Connect keeps stopping. SoundTap tries again');
    expect(container.textContent).not.toContain('The sound did not start');
  });

  // The settings line asks for the support bundle as the checks do, by the name of its button,
  // not a word of its own.
  it('asks for the support bundle in the words of the checks, in every language', async () => {
    vi.mocked(api.getSelfTest).mockResolvedValue(
      result({ checks: [{ id: 'settings', status: 'fail' }] })
    );
    for (const { code } of LANGS) {
      await loadLanguage(code);
      const t = makeT(code);
      const { findByText, container, unmount } = renderWithI18n(<SelfTestNotice speaker="hall" />, {
        lang: code,
      });
      await findByText(t('selfTestFailed', { version: '0.1.0-alpha.46' }));
      expect(container.textContent, code).toContain(t('checkDo_report'));
      unmount();
    }
  });

  it('goes away on OK and tells the speaker it was seen', async () => {
    vi.mocked(api.getSelfTest).mockResolvedValue(result());
    vi.mocked(api.markSelfTestSeen).mockResolvedValue(undefined);
    const { findByRole, container } = renderWithI18n(<SelfTestNotice speaker="hall" />);
    fireEvent.click(await findByRole('button', { name: 'OK' }));
    expect(api.markSelfTestSeen).toHaveBeenCalledWith('hall');
    expect(container.textContent).toBe('');
  });

  // Focus was in the card: it goes on to the page's next control, not back to the page's start.
  it('hands focus on to what follows it after OK', async () => {
    vi.mocked(api.getSelfTest).mockResolvedValue(result());
    vi.mocked(api.markSelfTestSeen).mockResolvedValue(undefined);
    const { findByRole, getByRole } = renderWithI18n(
      <>
        <SelfTestNotice speaker="hall" />
        <button type="button">Volume</button>
      </>
    );
    const ok = await findByRole('button', { name: 'OK' });
    act(() => ok.focus());
    fireEvent.click(ok);
    await waitFor(() =>
      expect(document.activeElement).toBe(getByRole('button', { name: 'Volume' }))
    );
  });

  it('shows nothing once seen', async () => {
    vi.mocked(api.getSelfTest).mockResolvedValue(result({ seen: true }));
    const { container } = renderWithI18n(<SelfTestNotice speaker="hall" />);
    await waitFor(() => expect(api.getSelfTest).toHaveBeenCalled());
    expect(container.textContent).toBe('');
  });
});
