// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, describe, it, expect, vi } from 'vitest';
import { renderHook, act } from '@testing-library/react';
import { useRoomUpdate } from './updates';
import { UPDATE_MAX_POLLS, UPDATE_POLL_MS, useCoreUpdate } from './useCoreUpdate';
import * as api from '../lib/api';
import * as health from '../lib/api/health';
import { version } from './testFixtures';
import type { VersionInfo } from '../lib/types';

vi.mock('../lib/api/health', () => ({ getInstallFailures: vi.fn() }));
vi.mock('../lib/api', () => ({
  getTrial: vi.fn(),
  getVersion: vi.fn(),
  startCoreUpdate: vi.fn(),
}));
vi.mock('../lib/i18n', () => ({ useI18n: () => ({ t: (k: string) => k }) }));

const core = (os: string): VersionInfo => version({ version: '0.1.0', os });
const report = { size: 1, modules: [], kernel: 'mainline', models: ['st10'], installable: true };

afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
});

// Once started (the card asks first): the speaker installs the release it fetched, restarts into it on its own, and the
// page follows it away and back (ADR 0048).
describe('useCoreUpdate', () => {
  // On an untested model the start is confirmed by its owner (ADR 0146).
  it('points to the question while the speaker waits for its answer', async () => {
    const refused = Object.assign(new Error('x'), { status: 409, code: 'boot_unconfirmed' });
    vi.mocked(api.startCoreUpdate).mockRejectedValue(refused);
    vi.mocked(api.getTrial).mockResolvedValueOnce({ active: true, secondsLeft: 3600 });
    const { result } = renderHook(() => useCoreUpdate('Attic', '0.2.0'));
    await act(async () => result.current.install());
    expect(result.current).toMatchObject({ phase: 'error', text: 'trialUpdates' });
    // Not on trial: it is only still checking its last update.
    vi.mocked(api.getTrial).mockResolvedValueOnce({ active: false, secondsLeft: 0 });
    await act(async () => result.current.install());
    expect(result.current.text).toBe('coreInstallFailed (errBootUnconfirmed)');
  });

  it('follows the install, the restart and the new Core', async () => {
    vi.useFakeTimers();
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      restarting: true,
    });
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(core('0.1.0'))
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0'));
    const room = renderHook(() => useRoomUpdate({ id: 'Kitchen' }));
    expect(result.current.stage).toBeNull();
    await act(async () => result.current.install());
    expect(api.startCoreUpdate).toHaveBeenCalledWith('Kitchen');
    expect(result.current.phase).toBe('busy');
    expect(room.result.current?.stage).toBe('restart');
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    expect(result.current.phase).toBe('busy');
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS));
    expect(result.current.stage).toBe('restart');
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS));
    expect(room.result.current).toBeNull();
    expect(result.current.stage).toBe('check');
    expect(result.current.phase).toBe('updated');
  });

  it('releases the local room when the speaker never returns', async () => {
    vi.useFakeTimers();
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      restarting: true,
    });
    vi.mocked(api.getVersion).mockResolvedValue(null);
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0'));
    const room = renderHook(() => useRoomUpdate({ id: 'Kitchen' }));
    await act(async () => result.current.install());
    expect(room.result.current?.phase).toBe('busy');
    await act(async () => vi.advanceTimersByTimeAsync(6000 + UPDATE_MAX_POLLS * UPDATE_POLL_MS));
    expect(result.current.phase).toBe('error');
    expect(room.result.current).toBeNull();
  });

  it('shows how far the speaker says it is while it downloads and writes the release', async () => {
    vi.useFakeTimers();
    let answer: (r: Awaited<ReturnType<typeof api.startCoreUpdate>>) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((r) => {
        answer = r;
      })
    );
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 62 }))
      .mockResolvedValueOnce(core('0.1.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0'));
    await act(async () => {
      void result.current.install();
    });
    expect(result.current.phase).toBe('busy');
    expect(result.current.progress).toBeNull();
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    expect(result.current.progress).toBe(62);
    // Without a number from the speaker none is shown.
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS));
    expect(result.current.progress).toBeNull();
    await act(async () => answer({ ...report, installed: true, reason: 'Reboot to run it.' }));
    expect(result.current.phase).toBe('done');
    expect(result.current.progress).toBeNull();
  });

  it('says so when the speaker comes back on the Core it had', async () => {
    vi.useFakeTimers();
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      restarting: true,
    });
    vi.mocked(api.getVersion).mockResolvedValueOnce(null).mockResolvedValue(core('0.1.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    await act(async () => vi.advanceTimersByTimeAsync(6000 + 2 * UPDATE_POLL_MS));
    expect(result.current.phase).toBe('error');
    expect(result.current.text).toBe('coreInstallFailed');
  });

  // Between its answer and its restart the speaker still answers on the release it ran, with
  // no install under way, for a moment: one such read after a read without answer is no fall
  // back.
  it('goes on following when one read falls between the answer and the restart', async () => {
    vi.useFakeTimers();
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      restarting: true,
    });
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce(core('0.1.0'))
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    await act(async () => vi.advanceTimersByTimeAsync(6000 + 3 * UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.0' });
  });

  // The time allowed counts from the last progress the speaker reported: a slow download of
  // several speakers at once is no failure while it gets on.
  it('allows the full time again while the speaker reports progress', async () => {
    vi.useFakeTimers();
    vi.mocked(api.startCoreUpdate).mockRejectedValueOnce(
      Object.assign(new Error('busy'), { status: 409, code: 'busy' })
    );
    const installing = version({ version: '0.1.0', os: '0.1.0', updateProgress: 10 });
    vi.mocked(api.getVersion).mockResolvedValue(installing);
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    await act(async () => vi.advanceTimersByTimeAsync(6000 + UPDATE_MAX_POLLS * UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'busy', stage: 'download' });
    vi.mocked(api.getVersion).mockResolvedValue(null);
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_MAX_POLLS * UPDATE_POLL_MS));
    expect(result.current.phase).toBe('error');
  });

  // The speaker installs the newest release it finds when it is asked, which can be one that
  // came out after the page showed its card: only the version it ran before is a fall back.
  it('says the update is done when the speaker comes back on a newer release than offered', async () => {
    vi.useFakeTimers();
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      restarting: true,
    });
    vi.mocked(api.getVersion).mockResolvedValueOnce(null).mockResolvedValueOnce(core('0.3.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    await act(async () => vi.advanceTimersByTimeAsync(6000 + UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.3.0' });
  });

  // A phone that slept through the install loses the answer, and the one try again lands
  // while the speaker restarts. The speaker had said it was installing: the page follows it
  // instead of saying the install failed.
  it('follows a speaker that took the update on when its answer is lost', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    expect(result.current.progress).toBe(40);
    await act(async () => lose(new TypeError('Load failed')));
    expect(result.current.phase).toBe('busy');
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    expect(result.current.stage).toBe('restart');
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.0' });
  });

  // One read that gets no answer (a busy speaker writing its NAND, or the speaker that serves the
  // page restarting into its own update) is no restart: a speaker that then still says how far
  // its install is goes on installing, and the page follows it to the end.
  it('goes on following a speaker that still installs after a read without answer', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 70 }))
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    await act(async () => lose(new TypeError('Load failed')));
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    expect(result.current.stage).toBe('restart');
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'busy', stage: 'download', progress: 70 });
    await act(async () => vi.advanceTimersByTimeAsync(2 * UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.0' });
  });

  // The speaker installs already: a page that lost its first request (its gateway restarted
  // into an update of its own), or another phone. Its busy answer is no failure: the page
  // follows that install. Busy with nothing installing (a backup restore) stays a refusal.
  it('follows the install a busy speaker already has under way', async () => {
    vi.useFakeTimers();
    const busy = Object.assign(new Error('another firmware operation is in progress'), {
      status: 409,
      code: 'busy',
    });
    vi.mocked(api.startCoreUpdate).mockRejectedValue(busy);
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 30 }))
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 80 }))
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    expect(result.current).toMatchObject({ phase: 'busy', stage: 'download', progress: 30 });
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    expect(result.current).toMatchObject({ phase: 'busy', stage: 'download', progress: 80 });
    await act(async () => vi.advanceTimersByTimeAsync(2 * UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.0' });

    vi.mocked(api.getVersion).mockResolvedValue(core('0.1.0'));
    const other = renderHook(() => useCoreUpdate('Attic', '0.2.0', '0.1.0'));
    await act(async () => other.result.current.install());
    expect(other.result.current.phase).toBe('error');
  });

  // A read of the progress still on its way when the answer is lost must not keep the page
  // on the download: the page follows the restart and ends either way.
  it('ends a followed update even when a progress read was still on its way', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    let late: (v: VersionInfo | null) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockReturnValueOnce(
        new Promise((r) => {
          late = r;
        })
      )
      .mockResolvedValue(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2 + UPDATE_POLL_MS));
    await act(async () => lose(new TypeError('Load failed')));
    await act(async () => late(version({ version: '0.1.0', os: '0.1.0', updateProgress: 90 })));
    await act(async () => vi.advanceTimersByTimeAsync(6000 + UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.0' });
  });

  // The speaker went on without the answer but its install failed: it stays on the release it
  // ran and counts one more failed install than before the update.
  it('says a followed install failed once the speaker counts one more failure', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(health.getInstallFailures).mockResolvedValueOnce(2).mockResolvedValue(3);
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockResolvedValue(core('0.1.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    await act(async () => lose(new TypeError('Load failed')));
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    expect(result.current).toMatchObject({ phase: 'error', text: 'coreInstallFailed' });
  });

  // An older speaker does not count failed installs: the page follows it as before.
  it('goes on following a speaker that does not count failed installs', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(health.getInstallFailures).mockResolvedValue(null);
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockResolvedValue(core('0.1.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    await act(async () => lose(new TypeError('Load failed')));
    await act(async () => vi.advanceTimersByTimeAsync(6000 + UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'busy', stage: 'restart' });
  });

  // The retry of a lost answer reached the speaker after its restart, before it could fetch
  // the release list (its clock not set yet): it runs the new release all the same.
  it('follows a speaker that took the update on when the retry finds it not ready', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(health.getInstallFailures).mockResolvedValue(null);
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockResolvedValue(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    await act(async () =>
      lose(Object.assign(new Error('clock not set'), { status: 503, code: 'clock_not_set' }))
    );
    expect(result.current.phase).toBe('busy');
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.0' });
  });

  // Reached through another speaker whose link to it dropped mid-install: that one answers 502
  // while the speaker goes on installing, or is away.
  it('follows a speaker still installing, or away, behind a gateway answer', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(health.getInstallFailures).mockResolvedValue(null);
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 60 }))
      .mockResolvedValueOnce(null)
      .mockResolvedValue(core('0.2.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    await act(async () => lose(Object.assign(new Error('device unreachable'), { status: 502 })));
    expect(result.current.phase).toBe('busy');
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    expect(result.current.stage).toBe('restart');
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.0' });
  });

  // A speaker that answered it restarts and is still up a moment later failed nothing.
  it('goes on following a speaker about to restart that counts no new failure', async () => {
    vi.useFakeTimers();
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      restarting: true,
    });
    vi.mocked(health.getInstallFailures).mockResolvedValue(2);
    vi.mocked(api.getVersion).mockResolvedValue(core('0.1.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    await act(async () => vi.advanceTimersByTimeAsync(6000 + UPDATE_POLL_MS));
    expect(result.current).toMatchObject({ phase: 'busy', stage: 'restart' });
  });

  // A download that broke off with the speaker still on the release it ran failed there and
  // then: the page says so at once.
  it('says a gateway failure at once when the speaker still runs the release it ran', async () => {
    vi.useFakeTimers();
    let lose: (err: unknown) => void = vi.fn();
    vi.mocked(api.startCoreUpdate).mockReturnValueOnce(
      new Promise((_, reject) => {
        lose = reject;
      })
    );
    vi.mocked(api.getVersion)
      .mockResolvedValueOnce(version({ version: '0.1.0', os: '0.1.0', updateProgress: 40 }))
      .mockResolvedValue(core('0.1.0'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => {
      void result.current.install();
    });
    await act(async () => vi.advanceTimersByTimeAsync(UPDATE_POLL_MS / 2));
    await act(async () =>
      lose(
        Object.assign(new Error('the SoundTap release could not be downloaded'), { status: 502 })
      )
    );
    expect(result.current.phase).toBe('error');
  });

  // One that never said so may never have had the request: that is a failure to say.
  it('says the install failed when the answer is lost before the speaker took it on', async () => {
    vi.mocked(api.startCoreUpdate).mockRejectedValueOnce(new TypeError('Load failed'));
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    expect(result.current).toMatchObject({ phase: 'error', text: 'coreInstallFailed' });
  });

  it('follows nothing when the speaker did not restart', async () => {
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      reason: 'Reboot to run it.',
    });
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0'));
    await act(async () => result.current.install());
    expect(result.current.phase).toBe('done');
    expect(result.current.stage).toBeNull();
    expect(result.current.text).toBe('Reboot to run it.');
    expect(api.getVersion).not.toHaveBeenCalled();
  });

  it('says the update is done when a retry reaches the speaker after its restart', async () => {
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({ status: 'current', version: '0.2.0' });
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    expect(result.current).toMatchObject({
      phase: 'updated',
      stage: 'check',
      text: 'updateDone 0.2.0',
    });
  });

  it('tells a retry after the restart from a speaker that has nothing newer', async () => {
    vi.mocked(api.startCoreUpdate)
      .mockResolvedValueOnce({ status: 'current', version: '0.2.1' })
      .mockResolvedValueOnce({ status: 'current', version: '0.1.0' })
      .mockResolvedValueOnce({ status: 'current', version: '0.2.1' });
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0', '0.1.0'));
    await act(async () => result.current.install());
    expect(result.current).toMatchObject({ phase: 'updated', text: 'updateDone 0.2.1' });
    const same = renderHook(() => useCoreUpdate('Office', '0.2.0', '0.1.0'));
    await act(async () => same.result.current.install());
    expect(same.result.current).toMatchObject({ phase: 'done', text: 'upLatest' });
    const unknown = renderHook(() => useCoreUpdate('Hall', '0.2.0'));
    await act(async () => unknown.result.current.install());
    expect(unknown.result.current).toMatchObject({ phase: 'done', text: 'upLatest' });
  });

  it('says a result the speaker names by code in the language of the page', async () => {
    vi.mocked(api.startCoreUpdate).mockResolvedValueOnce({
      ...report,
      installed: true,
      reason: 'Reboot to run it.',
      reasonCode: 'installed',
    });
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0'));
    await act(async () => result.current.install());
    expect(result.current.text).toBe('firmwareResultInstalled');
  });

  it('says so when the install fails, and when nothing is newer', async () => {
    vi.mocked(api.startCoreUpdate)
      .mockRejectedValueOnce(new Error('the SoundTap release could not be downloaded'))
      .mockResolvedValueOnce({ status: 'current' });
    const { result } = renderHook(() => useCoreUpdate('Kitchen', '0.2.0'));
    await act(async () => result.current.install());
    expect(result.current.phase).toBe('error');
    expect(result.current.stage).toBeNull();
    await act(async () => result.current.install());
    expect(result.current.phase).toBe('done');
    expect(result.current.text).toBe('upLatest');
  });
});
