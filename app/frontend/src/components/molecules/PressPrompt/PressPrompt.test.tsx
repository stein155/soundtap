// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, expect, it, vi } from 'vitest';
import { PressPrompt } from '.';
import { resetSpeakerResources } from '../../../hooks/speaker/store';
import * as api from '../../../lib/api';
import { pressSpeaker, whilePress } from '../../../lib/base';
import type { VersionInfo } from '../../../lib/types';
import { act, renderWithI18n, screen } from '../../../test/render';
import { settingsFixture } from '../../../test/settings';

vi.mock('../../../lib/api', () => ({ getSettings: vi.fn(), getVersion: vi.fn() }));

const ST300 = 'SERIAL0000000300A';

// Holds a press request open until the returned function is called, with its answer.
function waitOn(url: string): (answer?: unknown) => void {
  let end: (answer: unknown) => void = vi.fn();
  void whilePress(
    'POST',
    url,
    async () =>
      new Promise<unknown>((resolve) => {
        end = resolve;
      })
  );
  return (answer) => {
    end(answer);
  };
}

const speakerSays = (
  confirm?: NonNullable<VersionInfo['confirm']>,
  confirmAction?: string
): VersionInfo => ({
  version: '1',
  os: '',
  app: '',
  commit: '',
  updatable: false,
  updateMode: 'unmanaged',
  api: 1,
  capabilities: [],
  ...(confirm && { confirm }),
  ...(confirmAction && { confirmAction }),
});

const status = () => screen.queryByRole('status')?.textContent;
const pass = async (ms: number) => act(async () => vi.advanceTimersByTimeAsync(ms));

describe('PressPrompt', () => {
  afterEach(() => {
    resetSpeakerResources();
    vi.mocked(api.getSettings).mockReset();
    vi.mocked(api.getVersion).mockReset();
    vi.useRealTimers();
  });

  // A Wi-Fi join from a phone on the setup network goes ahead without the press (ADR 0144):
  // the prompt waits until the speaker says it waits. These come first: a prompt another test
  // leaves behind would show once theirs has gone.
  it('asks for a Wi-Fi join only once the speaker waits for the press', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    vi.mocked(api.getVersion)
      // What an earlier request left behind shows nothing.
      .mockResolvedValueOnce(speakerSays('confirmed'))
      .mockResolvedValue(speakerSays('waiting', 'POST /api/wifi'));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/wifi');
    });
    expect(status()).toBeUndefined();
    await pass(1000);
    expect(status()).toBeUndefined();
    await pass(1000);
    expect(status()).toBe('Hold a button on the speaker, not volume, for two seconds to confirm');
    await act(async () => {
      end(new Response('{}'));
    });
    expect(status()).toBe('Confirmed');
    await pass(5000);
    expect(status()).toBeUndefined();
  });

  // Another client's request may wait meanwhile: a hold would confirm theirs.
  it('says nothing about a Wi-Fi join the speaker did not hold', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    vi.mocked(api.getVersion).mockResolvedValue(speakerSays('waiting', 'POST /api/pair'));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/wifi');
    });
    await pass(3000);
    expect(status()).toBeUndefined();
    await act(async () => {
      end(new Response('{}'));
    });
    expect(status()).toBeUndefined();
    await pass(5000);
    expect(status()).toBeUndefined();
  });

  it('asks for a Wi-Fi join on a speaker that does not name the waiting request', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    vi.mocked(api.getVersion).mockResolvedValue(speakerSays('waiting'));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/wifi');
    });
    expect(status()).toBeUndefined();
    await pass(1000);
    expect(status()).toBe('Hold a button on the speaker, not volume, for two seconds to confirm');
    await act(async () => {
      end(new Response('{"code":"not_confirmed"}', { status: 403 }));
    });
    expect(status()).toBe('Time ran out, try again');
    await pass(5000);
    expect(status()).toBeUndefined();
  });

  it('keeps asking for an earlier request while a Wi-Fi join is pending', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    vi.mocked(api.getVersion).mockResolvedValue(speakerSays('waiting', 'POST /api/reboot'));
    renderWithI18n(<PressPrompt />);
    let endReboot: (answer?: unknown) => void = vi.fn();
    let endJoin: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      endReboot = waitOn('/api/reboot');
      endJoin = waitOn('/api/wifi');
    });
    expect(status()).toBe('Hold a button on the speaker, not volume, for two seconds to confirm');
    await pass(2000);
    expect(status()).toBe('Hold a button on the speaker, not volume, for two seconds to confirm');
    await act(async () => {
      endJoin(new Response('{}'));
      endReboot(new Response('{}'));
    });
    expect(status()).toBe('Confirmed');
    await pass(5000);
    expect(status()).toBeUndefined();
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

  // The SoundTouch 300 has no buttons: there a preset held on the remote confirms, with the
  // soundbar on.
  it('asks for a preset held on the remote of a SoundTouch 300', async () => {
    vi.mocked(api.getSettings).mockImplementation(async (s) =>
      settingsFixture({ model: s === ST300 ? 'SoundTouch 300' : 'SoundTouch 10' })
    );
    renderWithI18n(<PressPrompt />);
    let end: () => void = vi.fn();
    await act(async () => {
      end = waitOn(`/api/devices/${ST300}/api/firmware?install=1`);
    });
    expect(screen.getByRole('status').textContent).toBe(
      'Switch the soundbar on, then hold a preset key on its remote for about three seconds'
    );
    expect(api.getSettings).toHaveBeenCalledWith(ST300);
    await act(async () => {
      end();
    });
  });

  // The request stays open for as long as the install takes: the press shows before that.
  it('says confirmed as soon as the speaker has seen the press', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    vi.mocked(api.getVersion)
      // What an earlier request left behind confirms nothing.
      .mockResolvedValueOnce(speakerSays('confirmed'))
      .mockResolvedValueOnce(speakerSays('waiting'))
      .mockResolvedValue(speakerSays('confirmed'));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/firmware?install=1');
    });
    await pass(1000);
    expect(status()).toContain('Hold a button');
    await pass(2000);
    expect(status()).toBe('Confirmed');
    await pass(5000);
    expect(status()).toBeUndefined();
    await act(async () => {
      end();
    });
  });

  it('says confirmed when the speaker answers, then goes', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/reboot');
    });
    await act(async () => {
      end(new Response('{}'));
    });
    expect(status()).toBe('Confirmed');
    await pass(5000);
    expect(status()).toBeUndefined();
  });

  it.each([
    ['a response', new Response('{"code":"not_confirmed"}', { status: 403 })],
    ['an upload', { kind: 'load', status: 403, body: '{"code":"not_confirmed"}' }],
  ])('says the window ended when %s says nobody confirmed', async (_name, answer) => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/firmware?install=1');
    });
    await act(async () => {
      end(answer);
    });
    expect(status()).toBe('Time ran out, try again');
    await pass(5000);
    expect(status()).toBeUndefined();
  });

  // The speaker's window starts when the request reaches it, so its answer comes after 60 s.
  it('still says so when the answer arrives at the end of the window', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    vi.mocked(api.getVersion).mockResolvedValue(speakerSays('waiting'));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/reboot');
    });
    await pass(60500);
    await act(async () => {
      end(new Response('{"code":"not_confirmed"}', { status: 403 }));
    });
    expect(status()).toBe('Time ran out, try again');
  });

  // An upload the speaker gives up on may end as a broken connection: its state says why.
  it('says the window ended when the speaker says so', async () => {
    vi.useFakeTimers();
    vi.mocked(api.getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 10' }));
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(speakerSays('waiting'))
      .mockResolvedValue(speakerSays('expired'));
    renderWithI18n(<PressPrompt />);
    let end: (answer?: unknown) => void = vi.fn();
    await act(async () => {
      end = waitOn('/api/firmware?install=1');
    });
    await pass(2000);
    expect(status()).toBe('Time ran out, try again');
    await act(async () => {
      end({ kind: 'error' });
    });
  });

  it('names the speaker a request goes to', () => {
    expect(pressSpeaker('/api/reboot')).toBe('');
    expect(pressSpeaker(`/api/devices/${ST300}/api/reboot`)).toBe(ST300);
  });
});
