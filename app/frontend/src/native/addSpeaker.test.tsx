// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { expectTrial } from '../hooks/trials';
import type { StockSpeaker } from '../lib/install/stock';
import { renderWithI18n, screen, waitFor } from '../test/render';
import type { AppTarget } from '../components/organisms/AddSpeaker/appTarget';
import { AppInstall } from '../components/organisms/AddSpeaker/appInstall.native';

// The app's own way from Add speaker (this test environment is the web page, which has none):
// after the wizard, the question of the speaker it installed on has to open.
type Told = StockSpeaker | null;
let done: [origin: string, speaker: Told] = ['', null];
vi.mock('./install', () => ({
  InstallWizard: ({ onDone }: { readonly onDone: (origin: string, speaker: Told) => void }) => (
    <button type="button" onClick={() => onDone(...done)}>
      open
    </button>
  ),
}));
vi.mock('../hooks/trials', () => ({ expectTrial: vi.fn() }));

const attic = { name: 'Attic', type: 'SoundTouch 30', deviceID: 'A0F6FD000030', untested: true };
const SETUP = 'http://192.168.42.1';
afterEach(() => {
  vi.resetAllMocks();
  vi.unstubAllGlobals();
});

async function finish(target: AppTarget, ...at: typeof done) {
  done = at;
  const onClose = vi.fn();
  renderWithI18n(<AppInstall target={target} onClose={onClose} />);
  await userEvent.setup().click(screen.getByRole('button', { name: 'open' }));
  expect(onClose).toHaveBeenCalled();
}

// What SoundTap says of itself at the address the wizard ended on.
const soundTap = (info: string | null) => {
  const fetched = vi.fn(async () =>
    info === null ? Promise.reject(new TypeError('no answer')) : Promise.resolve(new Response(info))
  );
  vi.stubGlobal('fetch', fetched);
  return fetched;
};
const expected = async (speaker: { ip: string; deviceID: string }) =>
  waitFor(() => expect(expectTrial).toHaveBeenCalledWith(speaker));

it('expects the question of a speaker that was found', async () => {
  soundTap(null);
  await finish({ ip: '192.0.2.30', speaker: attic }, 'http://192.0.2.30', attic);
  await expected({ ip: '192.0.2.30', deviceID: 'A0F6FD000030' });
});

it('expects it after setup mode too, by the id SoundTap goes by in the household', async () => {
  // Its serial, where Bose's software told the MAC: the speaker is listed by the serial.
  const fetched = soundTap('{"deviceId": "A0F6FD000030", "id": "070000P00000000AE"}');
  await finish('unseen', SETUP, attic);
  await expected({ ip: '192.168.42.1', deviceID: '070000P00000000AE' });
  expect(fetched).toHaveBeenCalledWith(`${SETUP}/api/info`, expect.anything());
});

it('goes by the id Bose’s software told when SoundTap tells none', async () => {
  soundTap(null);
  await finish('unseen', SETUP, attic);
  await expected({ ip: '192.168.42.1', deviceID: 'A0F6FD000030' });
});

it('asks SoundTap for the id when Bose’s software told nothing', async () => {
  soundTap('{"id": "A0F6FD000030", "name": "Attic"}');
  await finish('unseen', SETUP, null);
  await expected({ ip: '192.168.42.1', deviceID: 'A0F6FD000030' });
});
