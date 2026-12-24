// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { act, renderWithI18n, screen, waitFor, within } from '../../../test/render';
import { room } from '../../../hooks/testFixtures';
import {
  closeTrial,
  expectTrial,
  openTrial,
  readTrial,
  resetTrials,
  useShownTrial,
  useTrialWatch,
} from '../../../hooks/trials';
import type { Room } from '../../../hooks/useRooms';
import { endTrial, getSettings, getTrial, keepTrial, playTrialSound } from '../../../lib/api';
import { pressSpeaker, whilePress } from '../../../lib/base';
import { settingsFixture } from '../../../test/settings';
import { PressPrompt } from '../../molecules/PressPrompt';
import { PressHere } from '../../molecules/PressPrompt/here';
import { TrialSheet } from '.';
import { TrialCard, TrialNotice } from './notice';

vi.mock('../../../lib/api', () => ({
  getTrial: vi.fn(),
  keepTrial: vi.fn(),
  endTrial: vi.fn(),
  playTrialSound: vi.fn(),
  getSettings: vi.fn(),
  getVersion: vi.fn(async () => Promise.resolve(null)),
}));

const kitchen = room({ id: 'kitchen', name: 'Kitchen', self: true });
const attic = room({ id: 'attic', name: 'Attic', ip: '192.0.2.30' });
const rooms = [kitchen, attic];
const waiting = { active: true, secondsLeft: 23.5 * 3600 };
const over = { active: false, secondsLeft: 0 };
const refused = (status: number, code: string) => Object.assign(new Error(code), { status, code });

const notify = vi.fn();
const onOther = vi.fn();
function Page({ all }: { readonly all: readonly Room[] }) {
  useTrialWatch(all);
  const shown = useShownTrial();
  return (
    <>
      <PressPrompt />
      <TrialNotice rooms={all} lead={kitchen} />
      <TrialCard speaker="attic" updates />
      <TrialSheet
        rooms={all}
        notify={notify}
        press={shown && <PressHere speaker={shown.speaker} />}
        onOther={onOther}
      />
    </>
  );
}
const page = () => renderWithI18n(<Page all={rooms} />);
const dialog = async () => screen.findByRole('dialog', { name: 'Does SoundTap work?' });
// The question, opened from the notice.
async function ask() {
  const user = userEvent.setup();
  page();
  await user.click(await screen.findByRole('button', { name: 'Attic · Does SoundTap work?' }));
  const sheet = await dialog();
  // Its entrance: not drawn in the first frame.
  await waitFor(() => expect(sheet).toBeVisible());
  return { user, sheet: within(sheet) };
}
const closed = async () =>
  waitFor(() => expect(screen.queryByRole('dialog', { name: 'Does SoundTap work?' })).toBeNull());

beforeEach(() => {
  resetTrials();
  vi.mocked(getTrial).mockImplementation(async (id) => (id === 'attic' ? waiting : over));
});
afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
});

describe('a speaker on trial', () => {
  it('asks its owner, says until when, and stays once it works', async () => {
    vi.mocked(keepTrial).mockResolvedValue(true);
    const { user, sheet } = await ask();
    expect(sheet.getByText(/Do you hear sound from Attic/u)).toBeVisible();
    expect(sheet.getByText(/Attic goes back by itself in 23 hours/u)).toBeVisible();
    await user.click(sheet.getByRole('button', { name: 'Play test sound' }));
    expect(playTrialSound).toHaveBeenCalledWith('attic');
    await user.click(sheet.getByRole('button', { name: 'It works, keep SoundTap' }));
    expect(keepTrial).toHaveBeenCalledWith('attic');
    await closed();
    expect(notify).toHaveBeenCalledWith('SoundTap stays on Attic');
    expect(screen.queryByText(/Does SoundTap work/u)).toBeNull();
  });

  it('goes back only after one more question, and says what happens then', async () => {
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It doesn’t work, go back' }));
    const sure = await screen.findByRole('dialog', { name: 'Go back to the previous software?' });
    expect(sure).toHaveTextContent('Attic restarts with the software it had before');
    expect(endTrial).not.toHaveBeenCalled();
    await user.click(within(sure).getByRole('button', { name: 'Go back' }));
    expect(endTrial).toHaveBeenCalledWith('attic');
    expect(await sheet.findByText(/Attic is going back/u)).toBeVisible();
    expect(sheet.getByText(/disappears from SoundTap/u)).toBeVisible();
    // No notice left to answer.
    expect(screen.queryByRole('button', { name: /Attic · /u })).toBeNull();
    await user.click(sheet.getByRole('button', { name: 'Choose another speaker' }));
    expect(onOther).toHaveBeenCalled();
  });

  // The keys of such a model were never tried: without them there is another way.
  it('tells the way back without a key when nobody held one', async () => {
    vi.mocked(endTrial).mockRejectedValue(refused(403, 'not_confirmed'));
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It doesn’t work, go back' }));
    await user.click(await screen.findByRole('button', { name: 'Go back' }));
    expect(await sheet.findByRole('alert')).toHaveTextContent('nobody held a button');
    expect(sheet.getByText(/leave the question unanswered: Attic goes back/u)).toBeVisible();
  });

  it('does not promise that where the speaker cannot go back', async () => {
    vi.mocked(endTrial).mockRejectedValue(refused(501, 'unsupported'));
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It doesn’t work, go back' }));
    await user.click(await screen.findByRole('button', { name: 'Go back' }));
    expect(await sheet.findByRole('alert')).toHaveTextContent('this speaker cannot do that');
    expect(sheet.queryByText(/leave the question unanswered/u)).toBeNull();
  });

  it('closes when the answer was already given on another phone', async () => {
    vi.mocked(keepTrial).mockRejectedValue(refused(409, 'conflict'));
    const { user, sheet } = await ask();
    vi.mocked(getTrial).mockResolvedValue(over);
    await user.click(sheet.getByRole('button', { name: 'It works, keep SoundTap' }));
    await closed();
    expect(notify).not.toHaveBeenCalled();
    expect(screen.queryByText(/Does SoundTap work/u)).toBeNull();
  });

  it.each([
    [412, 'precondition_failed', /muted or its volume is at 0/u],
    [503, 'unavailable', /That counts as no sound/u],
    [409, 'busy', /busy with another task/u],
  ])('says why there was no test sound: %i %s', async (status, code, text) => {
    vi.mocked(playTrialSound).mockRejectedValue(refused(status, code));
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'Play test sound' }));
    expect(await sheet.findByRole('alert')).toHaveTextContent(text);
  });

  it('says that an answer is kept when only the speaker’s own part failed', async () => {
    vi.mocked(keepTrial).mockResolvedValue(false);
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It works, keep SoundTap' }));
    await closed();
    expect(notify).toHaveBeenCalledWith(expect.stringContaining('Your answer is saved.'));
  });

  it('keeps asking when the answer was not saved', async () => {
    vi.mocked(keepTrial).mockRejectedValue(refused(500, 'internal'));
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It works, keep SoundTap' }));
    expect(await sheet.findByRole('alert')).toHaveTextContent('Couldn’t save your answer.');
    expect(notify).not.toHaveBeenCalled();
  });

  // Another speaker of an older release passes the request on, and does not wait for the key.
  it('tells the way back without a key when the request got lost', async () => {
    vi.mocked(endTrial).mockRejectedValue(refused(502, 'unavailable'));
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It doesn’t work, go back' }));
    await user.click(await screen.findByRole('button', { name: 'Go back' }));
    expect(await sheet.findByText(/leave the question unanswered: Attic goes back/u)).toBeVisible();
  });

  it('opens again without the error of the last time', async () => {
    vi.mocked(playTrialSound).mockRejectedValue(refused(409, 'busy'));
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'Play test sound' }));
    await sheet.findByRole('alert');
    act(() => closeTrial());
    await closed();
    act(() => openTrial('attic'));
    expect(within(await dialog()).queryByRole('alert')).toBeNull();
  });

  it('is asked on the Updates page too', async () => {
    const user = userEvent.setup();
    page();
    expect(await screen.findByText(/^Updates wait until you say/u)).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Answer' }));
    expect(await dialog()).toBeInTheDocument();
  });
});

// Going back as it is on a speaker: it waits for a key held there.
const HOLD = 'Hold a button on the speaker, not volume, for two seconds to confirm';
const BACK = '/api/devices/attic/api/trial/back';
describe('while going back waits for a key', () => {
  let end: (answer: unknown) => void = vi.fn();
  beforeEach(() => {
    vi.mocked(getSettings).mockResolvedValue(settingsFixture({ model: 'SoundTouch 30' }));
    vi.mocked(endTrial).mockImplementation(async () => {
      await whilePress(
        'POST',
        BACK,
        async () =>
          new Promise((resolve) => {
            end = resolve;
          })
      );
      return { status: 'going_back' };
    });
  });
  const goBack = async () => {
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It doesn’t work, go back' }));
    await user.click(await screen.findByRole('button', { name: 'Go back' }));
    return { user, sheet };
  };

  // On Android the prompt over the page lies under every sheet.
  it('the sheet asks for it, and only the sheet', async () => {
    expect(pressSpeaker(BACK)).toBe('attic');
    const { sheet } = await goBack();
    expect(await sheet.findByText(HOLD)).toBeVisible();
    expect(screen.getAllByText(HOLD)).toHaveLength(1);
    await act(async () => end(new Response('{}')));
    expect(await sheet.findByText(/Attic is going back/u)).toBeVisible();
    expect(screen.queryByText(HOLD)).toBeNull();
    expect(screen.queryByText('Confirmed')).toBeNull();
  });

  it('the prompt over the page takes over once the sheet is closed', async () => {
    const { user, sheet } = await goBack();
    await sheet.findByText(HOLD);
    await user.click(sheet.getByRole('button', { name: 'Close' }));
    await closed();
    expect(screen.getByText(HOLD)).toBeVisible();
    await act(async () => end(new Response('{}')));
  });
});

describe('the last question before going back', () => {
  const SURE = { name: 'Go back to the previous software?' };
  const sureGone = async () => waitFor(() => expect(screen.queryByRole('dialog', SURE)).toBeNull());
  const doubt = async () => {
    const { user, sheet } = await ask();
    await user.click(sheet.getByRole('button', { name: 'It doesn’t work, go back' }));
    await screen.findByRole('dialog', SURE);
    return user;
  };

  it('is gone with the sheet, and not there when that opens again', async () => {
    await doubt();
    act(() => closeTrial());
    await sureGone();
    act(() => openTrial('attic'));
    expect(await dialog()).toBeInTheDocument();
    expect(screen.queryByRole('dialog', SURE)).toBeNull();
  });

  it('is gone once the question was answered elsewhere', async () => {
    await doubt();
    vi.mocked(getTrial).mockResolvedValue(over);
    await act(async () => {
      await readTrial('attic');
    });
    await sureGone();
    vi.mocked(getTrial).mockResolvedValue(waiting);
    await act(async () => {
      await readTrial('attic');
    });
    act(() => openTrial('attic'));
    expect(await dialog()).toBeInTheDocument();
    expect(screen.queryByRole('dialog', SURE)).toBeNull();
  });

  it('is not carried over to another speaker', async () => {
    await doubt();
    vi.mocked(getTrial).mockResolvedValue(waiting);
    await act(async () => {
      await readTrial('kitchen');
    });
    act(() => openTrial('kitchen'));
    await sureGone();
    expect(screen.getByText(/Do you hear sound from Kitchen/u)).toBeVisible();
    expect(endTrial).not.toHaveBeenCalled();
  });
});

describe('a speaker that cannot go back by itself', () => {
  beforeEach(() => {
    vi.mocked(getTrial).mockImplementation(async (id) =>
      id === 'attic' ? { ...waiting, noWayBack: true } : over
    );
  });

  it('says so and offers no way back', async () => {
    const { user, sheet } = await ask();
    expect(
      sheet.getByText('Attic cannot go back to the previous software by itself.')
    ).toBeVisible();
    expect(sheet.queryByText(/in 23 hours/u)).toBeNull();
    expect(sheet.queryByRole('button', { name: 'It doesn’t work, go back' })).toBeNull();
    await user.click(sheet.getByRole('button', { name: 'It works, keep SoundTap' }));
    expect(keepTrial).toHaveBeenCalledWith('attic');
    await closed();
  });

  it('does not say on its pages that SoundTap may leave', async () => {
    renderWithI18n(<TrialCard speaker="attic" />);
    await act(async () => {
      await readTrial('attic');
    });
    expect(screen.getByText(/^Updates wait until you say/u)).toBeVisible();
    expect(screen.queryByText(/SoundTap stays only/u)).toBeNull();
  });
});

describe('asking the speakers', () => {
  it('opens the question by itself on the speaker SoundTap was just put on', async () => {
    expectTrial({ ip: '192.0.2.30', deviceID: 'A0F6FD000030' });
    page();
    expect(await dialog()).toBeInTheDocument();
  });

  it('waits for that speaker to be there', async () => {
    expectTrial({ ip: '192.0.2.30', deviceID: 'A0F6FD000030' });
    const view = renderWithI18n(<Page all={[kitchen]} />);
    await waitFor(() => expect(getTrial).toHaveBeenCalledWith('kitchen'));
    expect(screen.queryByRole('dialog')).toBeNull();
    view.rerender(<Page all={rooms} />);
    expect(await dialog()).toBeInTheDocument();
  });

  it('asks again every minute only where a question is open, and lets it go once answered', async () => {
    vi.useFakeTimers();
    page();
    await act(async () => vi.advanceTimersByTimeAsync(0));
    act(() => openTrial('attic'));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    vi.mocked(getTrial).mockClear();
    vi.mocked(getTrial).mockResolvedValue(over);
    await act(async () => vi.advanceTimersByTimeAsync(60_000));
    expect(vi.mocked(getTrial).mock.calls).toEqual([['attic']]);
    await act(async () => vi.advanceTimersByTimeAsync(1000));
    expect(screen.queryByText(/Does SoundTap work/u)).toBeNull();
  });

  const tick = async (ms: number) => act(async () => vi.advanceTimersByTimeAsync(ms));

  it('opens it later when the first answer came too early', async () => {
    vi.useFakeTimers();
    vi.mocked(getTrial).mockResolvedValue(over);
    expectTrial({ ip: '192.0.2.30', deviceID: 'A0F6FD000030' });
    page();
    await tick(0);
    expect(screen.queryByRole('dialog')).toBeNull();
    vi.mocked(getTrial).mockImplementation(async (id) => (id === 'attic' ? waiting : over));
    await tick(60_000);
    expect(screen.getByRole('dialog', { name: 'Does SoundTap work?' })).toBeInTheDocument();
  });

  it('never puts another speaker in place of the one on show', async () => {
    vi.useFakeTimers();
    vi.mocked(getTrial).mockResolvedValue(waiting);
    page();
    await tick(0);
    act(() => {
      openTrial('kitchen');
      expectTrial({ ip: '192.0.2.30', deviceID: 'A0F6FD000030' });
    });
    await tick(60_000);
    expect(screen.getByText(/Do you hear sound from Kitchen/u)).toBeInTheDocument();
    act(() => closeTrial());
    await tick(60_000);
    expect(screen.getByText(/Do you hear sound from Attic/u)).toBeInTheDocument();
  });

  it('says that a speaker went back once its time is over and it is gone', async () => {
    vi.useFakeTimers();
    vi.mocked(getTrial).mockImplementation(async (id) =>
      id === 'attic' ? { active: true, secondsLeft: 30 } : over
    );
    const view = page();
    await tick(0);
    act(() => openTrial('attic'));
    view.rerender(<Page all={[kitchen, { ...attic, online: false }]} />);
    await tick(60_000);
    expect(screen.getByText(/Attic is going back/u)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Attic · /u })).toBeNull();
  });

  it('keeps the question while the speaker does not answer', async () => {
    page();
    await screen.findByRole('button', { name: 'Attic · Does SoundTap work?' });
    vi.mocked(getTrial).mockResolvedValue(null);
    await act(async () => {
      expect(await readTrial('attic')).toBeNull();
    });
    expect(screen.getByRole('button', { name: 'Attic · Does SoundTap work?' })).toBeVisible();
  });
});
