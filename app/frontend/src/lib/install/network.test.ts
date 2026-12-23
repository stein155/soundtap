// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { follow } from './network';
import type { UpdateStatus } from './stock';

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

const installing: UpdateStatus = { state: 'installing', percent: 40 };

// Follows a speaker that answers these in turn, and the last of them from then on.
function following(...answers: (UpdateStatus | null)[]) {
  const updateStatus = vi.fn(
    async () => (answers.length > 1 ? answers.shift() : answers[0]) ?? null
  );
  const ended = vi.fn();
  const sink = { cancelled: () => false, log: vi.fn(), phase: vi.fn() };
  void follow('10.0.0.20', sink, (key) => key, { updateStatus }).then(ended);
  return { updateStatus, ended };
}

it('goes on following a speaker that misses a check or two', async () => {
  const { updateStatus, ended } = following(installing, null, null, installing, null, installing);
  await vi.advanceTimersByTimeAsync(30_000);
  expect(updateStatus.mock.calls.length).toBeGreaterThan(6);
  expect(ended).not.toHaveBeenCalled();
});

it('takes a speaker that stays away for a restart', async () => {
  const { updateStatus, ended } = following(installing, null);
  await vi.advanceTimersByTimeAsync(6000);
  expect(ended).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(3000);
  expect(ended).toHaveBeenCalledWith(true);
  expect(updateStatus).toHaveBeenCalledTimes(4);
});
