// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithI18n } from '../../../test/render';
import { getJSON, sendWithin } from '../../../lib/api/http';
import type { Room } from '../../../hooks/useRooms';
import { installT } from '../../../native/install/messages';
import { follow, ProgressStalled } from '../../../lib/install/network';
import { ContactLost, install, useAddSpeaker, whyFailed } from './useAddSpeaker';
import { isRoom } from './isRoom';
import { AddSpeaker } from '.';

vi.mock('../../../lib/api/http', () => ({ getJSON: vi.fn(), sendWithin: vi.fn() }));

const self: Room = {
  id: 'A0F6FD000009',
  name: 'Living room',
  model: 'SoundTouch 10',
  ip: '192.0.2.9',
  online: true,
  self: true,
  now: null,
  volume: 20,
  sources: [],
  linkedTo: null,
};
const study = { name: 'Study', type: 'SoundTouch 10', ip: '192.0.2.2', deviceID: 'A0F6FD000001' };

beforeEach(() => {
  vi.mocked(getJSON).mockReset();
  vi.mocked(sendWithin).mockReset();
});

it('searches only after a press on Scan', async () => {
  const user = userEvent.setup();
  vi.mocked(getJSON).mockResolvedValueOnce({ id: self.id }).mockResolvedValueOnce([study]);
  const view = renderWithI18n(<AddSpeaker rooms={[self]} onOpen={vi.fn()} />);
  expect(view.getByText('Install SoundTap on another speaker')).toBeVisible();
  expect(view.queryByText('Searching your Wi-Fi network…')).toBeNull();
  expect(getJSON).not.toHaveBeenCalled();
  await user.click(view.getByText('Scan'));
  expect(await view.findByText('Study')).toBeVisible();
});

it('goes back from a speaker to the list, not off the page', async () => {
  const user = userEvent.setup();
  const deeper: { back: (() => void) | null } = { back: null };
  vi.mocked(getJSON)
    .mockResolvedValueOnce({ id: self.id })
    .mockResolvedValueOnce([study])
    .mockResolvedValueOnce([study]);
  const view = renderWithI18n(
    <AddSpeaker
      rooms={[self]}
      onOpen={vi.fn()}
      onDeeper={(back) => {
        deeper.back = back;
      }}
    />
  );
  await user.click(view.getByText('Scan'));
  await view.findByText('Study');
  expect(deeper.back).toBeNull();
  await user.click(view.getByText('Install'));
  expect(deeper.back).not.toBeNull();
  await user.keyboard('{Escape}');
  expect(await view.findByText('Still with Bose software')).toBeVisible();
  expect(deeper.back).toBeNull();
});

it('installs only after the owner agrees, and then goes to the speaker', async () => {
  const user = userEvent.setup();
  const onOpen = vi.fn();
  vi.mocked(getJSON)
    .mockResolvedValueOnce({ id: self.id })
    .mockResolvedValueOnce([study, { ...self, type: self.model, deviceID: self.id }])
    .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
    .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
    .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
    .mockResolvedValueOnce({ done: true, name: 'Zolder', id: 'SN0001' });
  const view = renderWithI18n(<AddSpeaker rooms={[self]} onOpen={onOpen} />);
  await user.click(view.getByText('Scan'));
  expect(await view.findByText('Still with Bose software')).toBeVisible();
  // The speaker behind the page is listed as any other, once.
  expect(view.getByText('SoundTap already installed')).toBeVisible();
  expect(view.getAllByText('Living room')).toHaveLength(1);
  expect(view.getAllByText('Install')).toHaveLength(1);
  await user.click(view.getByText('Install'));
  expect(
    view.getByText('Note: SoundTap completely replaces Bose’s software on this speaker.')
  ).toBeVisible();
  expect(view.queryByText(/Bose app/u)).toBeNull();
  await user.click(view.getByText('Install SoundTap'));
  expect(sendWithin).not.toHaveBeenCalled();
  await user.click(view.getByRole('checkbox'));
  await user.click(view.getByText('Install SoundTap'));
  expect(await view.findByText('SoundTap is installed!')).toBeVisible();
  expect(sendWithin).toHaveBeenCalledWith(
    '/api/stock/A0F6FD000001',
    'POST',
    expect.objectContaining({ body: { confirm: true }, speaker: self.id })
  );
  // Every request after the first goes to the speaker that answered it, even when
  // soundtap.local moves to another speaker meanwhile.
  expect(
    vi
      .mocked(getJSON)
      .mock.calls.slice(1)
      .map((call) => call[1])
  ).toEqual(Array(5).fill(self.id));
  // Named as SoundTap kept it, not by Bose's default name.
  expect(view.queryByText(/Study/u)).toBeNull();
  await user.click(view.getByText('Go to Zolder'));
  expect(onOpen).toHaveBeenCalledWith(
    expect.objectContaining({ deviceID: 'A0F6FD000001', id: 'SN0001' })
  );
});

// SoundTap lists a speaker by its serial, where Bose's software told its MAC, and a SoundTouch
// 20 often comes back at another address: the id SoundTap answered with finds it.
it('finds the speaker it installed among the rooms by the id SoundTap goes by', () => {
  const zolder: Room = { ...self, id: 'SN0001', name: 'Zolder', ip: '192.0.2.40', self: false };
  expect(isRoom(zolder, { ...study, id: 'SN0001' })).toBe(true);
  expect(isRoom(zolder, study)).toBe(false);
});

// A model SoundTap has not run on yet (ADR 0146): the list says so, and one more question comes
// before the install. Only its yes reaches the speaker as untested.
it('asks once more before it installs on an untested model', async () => {
  const user = userEvent.setup();
  const onOpen = vi.fn();
  const attic = { ...study, name: 'Attic', type: 'SoundTouch 30', untested: true };
  vi.mocked(getJSON)
    .mockResolvedValueOnce({ id: self.id })
    .mockResolvedValueOnce([attic])
    .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
    .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
    .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
    .mockResolvedValueOnce({ done: true, name: 'Attic' });
  const view = renderWithI18n(<AddSpeaker rooms={[self]} onOpen={onOpen} />);
  await user.click(view.getByText('Scan'));
  expect(await view.findByText('Not tested on this model yet')).toBeVisible();
  await user.click(view.getByText('Install'));
  await user.click(view.getByRole('checkbox'));
  await user.click(view.getByText('Install SoundTap'));
  const ask = await view.findByRole('dialog', { name: 'Not tested on this model yet' });
  expect(ask).toHaveTextContent('Without an answer within 24 hours');
  expect(ask).toHaveTextContent('goes back to Bose’s software by itself');
  expect(sendWithin).not.toHaveBeenCalled();
  // Cancel installs nothing.
  await user.click(within(ask).getByRole('button', { name: 'Cancel' }));
  await waitFor(() => expect(view.queryByRole('dialog')).toBeNull());
  expect(sendWithin).not.toHaveBeenCalled();
  await user.click(view.getByText('Install SoundTap'));
  await user.click(await view.findByRole('button', { name: 'Install anyway' }));
  expect(await view.findByText(/SoundTap then asks whether sound and network work/u)).toBeVisible();
  expect(sendWithin).toHaveBeenCalledWith(
    '/api/stock/A0F6FD000001',
    'POST',
    expect.objectContaining({ body: { confirm: true, untested: true } })
  );
  await user.click(view.getByText('Go to Attic'));
  expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ untested: true }));
});

// A web page says nothing of setup mode. (The app's own way through
// setup mode is not tested here: this test environment is the web page.)
it('says when it finds nothing, without a word on setup mode', async () => {
  const user = userEvent.setup();
  vi.mocked(getJSON).mockResolvedValueOnce({ id: self.id }).mockResolvedValueOnce([]);
  const view = renderWithI18n(<AddSpeaker rooms={[self]} onOpen={vi.fn()} />);
  await user.click(view.getByText('Scan'));
  expect(await view.findByText('No SoundTouch speakers found')).toBeVisible();
  expect(
    view.getByText('Make sure your SoundTouch is on and connected to your Wi-Fi network.')
  ).toBeVisible();
  expect(view.queryByText(/Preset 2|setup mode/u)).toBeNull();
  expect(view.queryByText(/Living room/u)).toBeNull();
  expect(view.queryByText('My speaker is not listed')).toBeNull();
  expect(view.queryByText(/SoundTap app/u)).toBeNull();
});

it('stays on the way to setup mode when the search ends after it', async () => {
  let end: (found: never[]) => void = () => undefined;
  vi.mocked(getJSON)
    .mockResolvedValueOnce({ id: self.id })
    .mockReturnValueOnce(
      new Promise<never[]>((resolve) => {
        end = resolve;
      })
    );
  const { result } = renderHook(() => useAddSpeaker());
  act(() => result.current.find());
  await waitFor(() => expect(getJSON).toHaveBeenCalledTimes(2));
  act(() => result.current.setup());
  await act(async () => {
    end([]);
    return Promise.resolve();
  });
  expect(result.current.step).toEqual({ kind: 'setup' });
});

// The speakers found on Bose's software go by name, as the speakers do everywhere else.
it('lists the speakers it found by name', async () => {
  const user = userEvent.setup();
  const found = ['Study 10', 'attic', 'Study 2'].map((name, i) => ({
    ...study,
    name,
    ip: `192.0.2.${20 + i}`,
    deviceID: `A0F6FD00002${i}`,
  }));
  vi.mocked(getJSON).mockResolvedValueOnce({ id: self.id }).mockResolvedValueOnce(found);
  const view = renderWithI18n(<AddSpeaker rooms={[self]} onOpen={vi.fn()} />);
  await user.click(view.getByText('Scan'));
  await view.findByText('Study 10');
  const installs = view.getAllByRole('button', { name: /^Install · /u });
  expect(installs.map((b) => b.getAttribute('aria-label'))).toEqual([
    'Install · attic',
    'Install · Study 2',
    'Install · Study 10',
  ]);
});

// A speaker that just went back to Bose may still be a SoundTap room at its address until
// the household notices. Bose's software answering there is what counts: it is to install.
it('lists a speaker on Bose software even while a room still holds its address', async () => {
  const user = userEvent.setup();
  const stale: Room = { ...self, id: 'SN0002', name: 'Zolder', ip: study.ip, self: false };
  const kitchen: Room = { ...self, id: 'SN0003', name: 'Kitchen', ip: '192.0.2.3', self: false };
  vi.mocked(getJSON).mockResolvedValueOnce({ id: self.id }).mockResolvedValueOnce([study]);
  const view = renderWithI18n(<AddSpeaker rooms={[self, stale, kitchen]} onOpen={vi.fn()} />);
  await user.click(view.getByText('Scan'));
  expect(await view.findByText('Still with Bose software')).toBeVisible();
  expect(view.getByText('Study')).toBeVisible();
  expect(view.getAllByText('Install')).toHaveLength(1);
  expect(view.getByText('SoundTap already installed')).toBeVisible();
  expect(view.getByText('Kitchen')).toBeVisible();
  expect(view.queryByText('Zolder')).toBeNull();
});

it('offers no app when Bose software does not start the install', async () => {
  const user = userEvent.setup();
  vi.mocked(getJSON)
    .mockResolvedValueOnce({ id: self.id })
    .mockResolvedValueOnce([study])
    .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
    .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` });
  vi.mocked(sendWithin).mockRejectedValueOnce(Object.assign(new Error('refused'), { status: 502 }));
  const view = renderWithI18n(<AddSpeaker rooms={[self]} onOpen={vi.fn()} />);
  await user.click(view.getByText('Scan'));
  expect(
    await view.findByText('Install SoundTap on another SoundTouch speaker on your Wi-Fi network.')
  ).toBeVisible();
  await user.click(await view.findByText('Install'));
  await user.click(view.getByRole('checkbox'));
  await user.click(view.getByText('Install SoundTap'));
  expect(await view.findByText('That did not work')).toBeVisible();
  expect(view.getByText('With a computer')).toBeVisible();
  expect(view.queryByText(/SoundTap app/u)).toBeNull();
});

it('recovers from missed progress and restart reads without repeating start', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
      .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
      .mockRejectedValueOnce(new TypeError('offline'))
      .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
      .mockRejectedValueOnce(new TypeError('offline'))
      .mockResolvedValueOnce({ done: true });
    const result = install(study, installT('en'), () => false, {
      show: vi.fn(),
      recheck: false,
    });
    await vi.advanceTimersByTimeAsync(6000);
    expect(await result).toBe('done');
    expect(sendWithin).toHaveBeenCalledTimes(1);
  } finally {
    vi.useRealTimers();
  }
});

it('stops polling when contact stays lost', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
      .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
      .mockRejectedValue(new TypeError('offline'));
    const result = install(study, installT('en'), () => false, {
      show: vi.fn(),
      recheck: false,
    });
    const check = expect(result).rejects.toBeInstanceOf(ContactLost);
    await vi.advanceTimersByTimeAsync(60_000);
    await check;
    expect(sendWithin).toHaveBeenCalledTimes(1);
  } finally {
    vi.useRealTimers();
  }
});

it('offers a read-only check after a missed start reply', async () => {
  const user = userEvent.setup();
  vi.mocked(getJSON)
    .mockResolvedValueOnce({ id: self.id })
    .mockResolvedValueOnce([study])
    .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
    .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
    .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>', retained: true })
    .mockResolvedValueOnce({ done: true });
  vi.mocked(sendWithin).mockRejectedValueOnce(new TypeError('offline'));
  const view = renderWithI18n(<AddSpeaker rooms={[self]} onOpen={vi.fn()} />);
  await user.click(view.getByText('Scan'));
  await user.click(await view.findByText('Install'));
  await user.click(view.getByRole('checkbox'));
  await user.click(view.getByText('Install SoundTap'));
  expect(await view.findByText('The speaker is not responding')).toBeVisible();
  expect(view.getByText(/without starting another installation/u)).toBeVisible();
  await user.click(view.getByText('Check status'));
  expect(await view.findByText('SoundTap is installed!')).toBeVisible();
  expect(sendWithin).toHaveBeenCalledTimes(1);
});

// The speaker answers the start at once and verifies SoundTap on its own, so a phone
// that sleeps or drops the request no longer stops the install.
it('shows the speaker checking SoundTap, then why it could not start', async () => {
  vi.useFakeTimers();
  try {
    const show = vi.fn();
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
      .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', stage: 'verifying', percent: 40 })
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', stage: 'starting', percent: 100 })
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', stage: 'failed', reason: 'release' });
    vi.mocked(sendWithin).mockResolvedValueOnce({ status: 'ok', stage: 'verifying' });
    const result = install(study, installT('en'), () => false, { show, recheck: false });
    const why = result.then(
      () => null,
      (err: unknown) => whyFailed(err)
    );
    await vi.advanceTimersByTimeAsync(4000);
    expect(await why).toBe('whyRelease');
    expect(show).toHaveBeenCalledWith(40, 'verifying');
    expect(show).toHaveBeenCalledWith(0, 'waitingBose');
    expect(sendWithin).toHaveBeenCalledTimes(1);
  } finally {
    vi.useRealTimers();
  }
});

// The app can be newer than the newest release: that one refuses this model still.
it('says that the newest release does not go onto this model yet', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
      .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', stage: 'failed', reason: 'model' });
    vi.mocked(sendWithin).mockResolvedValueOnce({ status: 'ok', stage: 'verifying' });
    const attic = { ...study, type: 'SoundTouch 30', untested: true };
    const why = install(attic, installT('en'), () => false, { show: vi.fn(), recheck: false }).then(
      () => null,
      (err: unknown) => whyFailed(err)
    );
    await vi.advanceTimersByTimeAsync(4000);
    expect(await why).toBe('whyNotYet');
  } finally {
    vi.useRealTimers();
  }
});

it('follows Bose once the speaker has started it', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', stage: 'verifying', percent: 10 })
      .mockResolvedValueOnce({ xml: '<state>DOWNLOADING</state>', stage: 'started' })
      .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
      .mockResolvedValueOnce({ done: true });
    const result = install(study, installT('en'), () => false, { show: vi.fn(), recheck: false });
    await vi.advanceTimersByTimeAsync(6000);
    expect(await result).toBe('done');
    expect(sendWithin).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

// A start Bose took an hour ago but never ran does not hold off a new one.
it('starts again after a start Bose never ran', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', stage: 'started' })
      .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
      .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
      .mockResolvedValueOnce({ done: true });
    const result = install(study, installT('en'), () => false, { show: vi.fn(), recheck: false });
    await vi.advanceTimersByTimeAsync(6000);
    expect(await result).toBe('done');
    expect(sendWithin).toHaveBeenCalledTimes(1);
  } finally {
    vi.useRealTimers();
  }
});

// Bose already installing is no failure: the page follows its download.
it('follows Bose when it already installs', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
      .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', stage: 'verifying', percent: 90 })
      .mockResolvedValueOnce({ xml: '<state>DOWNLOADING</state>', stage: 'failed', reason: 'busy' })
      .mockResolvedValueOnce({ xml: '<state>DOWNLOADING</state> percentComplete="40"' })
      .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
      .mockResolvedValueOnce({ done: true });
    vi.mocked(sendWithin).mockResolvedValueOnce({ status: 'ok', stage: 'verifying' });
    const result = install(study, installT('en'), () => false, { show: vi.fn(), recheck: false });
    await vi.advanceTimersByTimeAsync(12_000);
    expect(await result).toBe('done');
    expect(sendWithin).toHaveBeenCalledTimes(1);
  } finally {
    vi.useRealTimers();
  }
});

const track = async (recheck = false) =>
  install(study, installT('en'), () => false, { show: vi.fn(), recheck });

it('propagates an HTTP error immediately when a target expires', async () => {
  const expired = Object.assign(new TypeError('unknown speaker'), { status: 404 });
  vi.mocked(getJSON).mockRejectedValueOnce(expired);
  await expect(track(true)).rejects.toBe(expired);
  expect(getJSON).toHaveBeenCalledTimes(1);
  expect(sendWithin).not.toHaveBeenCalled();
});

it('resumes a discovered download instead of sending a second start', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>DOWNLOADING</state>', retained: true })
      .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
      .mockResolvedValueOnce({ done: true });
    const result = track();
    await vi.advanceTimersByTimeAsync(3000);
    expect(await result).toBe('done');
    expect(sendWithin).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it('waits through idle on a recheck before reporting failure', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON).mockResolvedValue({ xml: '<state>IDLE</state>', retained: true });
    const result = track(true);
    await vi.advanceTimersByTimeAsync(57_000);
    expect(getJSON).toHaveBeenCalledTimes(20);
    await vi.advanceTimersByTimeAsync(6000);
    expect(await result).toBe('failed');
    expect(sendWithin).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it.each([true, false])('waits for an accepted start while idle (recheck %s)', async (recheck) => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>', retained: true, starting: true })
      .mockResolvedValueOnce({ xml: '<state>DOWNLOADING</state>' })
      .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
      .mockResolvedValueOnce({ done: true });
    const result = track(recheck);
    await vi.advanceTimersByTimeAsync(6000);
    expect(await result).toBe('done');
    expect(sendWithin).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it('reports failure when restart replies keep identifying a different speaker', async () => {
  vi.useFakeTimers();
  try {
    vi.mocked(getJSON)
      .mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' })
      .mockResolvedValue({ done: false, answered: true });
    const result = track(true);
    await vi.advanceTimersByTimeAsync(20 * 60_000);
    expect(await result).toBe('failed');
    expect(sendWithin).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it('bounds unchanged progress and checks again without a second install', async () => {
  vi.useFakeTimers();
  try {
    const read = vi.mocked(getJSON);
    read
      .mockResolvedValueOnce({ xml: '<state>IDLE</state>' })
      .mockResolvedValueOnce({ xml: `<clockTime utcTime="${Math.floor(Date.now() / 1000)}"/>` })
      .mockResolvedValue({ xml: '<state>DOWNLOADING</state> percentComplete="20"' });
    const check = expect(track()).rejects.toBeInstanceOf(ProgressStalled);
    await vi.advanceTimersByTimeAsync(240_000);
    read.mockResolvedValue({ xml: '<state>DOWNLOADING</state> percentComplete="21"' });
    await vi.advanceTimersByTimeAsync(240_000);
    read.mockResolvedValue({ xml: '<state>INSTALLING</state> percentComplete="10"' });
    await vi.advanceTimersByTimeAsync(240_000);
    read.mockResolvedValue({ xml: '<state>INSTALLING</state> percentComplete="9"' });
    expect(vi.getTimerCount()).toBeGreaterThan(0);
    await vi.advanceTimersByTimeAsync(63_000);
    await check;
    read.mockResolvedValueOnce({ xml: '<state>COMPLETED</state>' }).mockResolvedValueOnce({
      done: true,
    });
    expect(await track(true)).toBe('done');
    expect(sendWithin).toHaveBeenCalledTimes(1);
  } finally {
    vi.useRealTimers();
  }
});

it('does not renew the deadline when the speaker alternates between earlier states', async () => {
  vi.useFakeTimers();
  try {
    let count = 0;
    vi.mocked(getJSON).mockImplementation(async () => {
      count += 1;
      const xml = count % 2 === 1 ? '<state>DOWNLOADING</state>' : '<state>CHECKING</state>';
      return Promise.resolve({ xml });
    });
    const check = expect(track(true)).rejects.toBeInstanceOf(ProgressStalled);
    await vi.advanceTimersByTimeAsync(300_000);
    await check;
    expect(sendWithin).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it('keeps waiting for a slow download outside Add Speaker', async () => {
  vi.useFakeTimers();
  try {
    const updateStatus = vi.fn().mockResolvedValue({ state: 'downloading', percent: 5 });
    const sink = { cancelled: () => false, log: vi.fn(), phase: vi.fn() };
    const result = follow(study.ip, sink, installT('en'), { updateStatus });
    await vi.advanceTimersByTimeAsync(303_000);
    updateStatus.mockResolvedValueOnce({ state: 'completed', percent: 100 });
    await vi.advanceTimersByTimeAsync(3000);
    expect(await result).toBe(true);
  } finally {
    vi.useRealTimers();
  }
});
