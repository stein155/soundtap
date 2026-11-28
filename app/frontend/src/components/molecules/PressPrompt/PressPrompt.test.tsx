// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { PressPrompt } from '.';
import { resetSpeakerResources } from '../../../hooks/speaker/store';
import * as api from '../../../lib/api';
import { pressSpeaker, whilePress } from '../../../lib/base';
import { act, renderWithI18n, screen } from '../../../test/render';
import { settingsFixture } from '../../../test/settings';

vi.mock('../../../lib/api', () => ({ getSettings: vi.fn() }));

const ST300 = 'SERIAL0000000300A';

// Holds a press request open until the returned function is called.
function waitOn(url: string): () => void {
  let end: () => void = vi.fn();
  void whilePress(
    'POST',
    url,
    async () =>
      new Promise<void>((resolve) => {
        end = resolve;
      })
  );
  return () => {
    end();
  };
}

describe('PressPrompt', () => {
  afterEach(() => {
    resetSpeakerResources();
    vi.mocked(api.getSettings).mockReset();
  });

  it('asks for a button on the speaker while a request waits', async () => {
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    renderWithI18n(<PressPrompt />);
    expect(screen.queryByRole('status')).toBeNull();
    let end: () => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/reboot');
    });
    expect(screen.getByRole('status').textContent).toBe(
      'Hold a button on the speaker, not volume, for two seconds to confirm'
    );
    await act(async () => {
      end();
    });
    expect(screen.queryByRole('status')).toBeNull();
  });

  // The SoundTouch 300 has no buttons: there the remote's keys confirm.
  it('asks for a key on the remote of a SoundTouch 300', async () => {
    vi.mocked(api.getSettings).mockImplementation(async (s) =>
      settingsFixture({ model: s === ST300 ? 'SoundTouch 300' : 'SoundTouch 10' })
    );
    renderWithI18n(<PressPrompt />);
    let end: () => void = vi.fn();
    await act(async () => {
      end = waitOn(`/api/devices/${ST300}/api/firmware?install=1`);
    });
    expect(screen.getByRole('status').textContent).toBe(
      'Hold a key on the remote, not volume, for two seconds to confirm'
    );
    expect(api.getSettings).toHaveBeenCalledWith(ST300);
    await act(async () => {
      end();
    });
  });

  it('names the speaker a request goes to', () => {
    expect(pressSpeaker('/api/reboot')).toBe('');
    expect(pressSpeaker(`/api/devices/${ST300}/api/reboot`)).toBe(ST300);
  });
});
