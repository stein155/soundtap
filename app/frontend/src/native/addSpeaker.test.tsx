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

it('expects the question of a speaker that was found', async () => {
  await finish({ ip: '192.0.2.30', speaker: attic }, 'http://192.0.2.30', attic);
  expect(expectTrial).toHaveBeenCalledWith({ ip: '192.0.2.30', deviceID: 'A0F6FD000030' });
});

it('expects it after setup mode too, by the id Bose’s software told', async () => {
  await finish('unseen', SETUP, attic);
  expect(expectTrial).toHaveBeenCalledWith({ ip: '192.168.42.1', deviceID: 'A0F6FD000030' });
});

it('asks SoundTap for the id when Bose’s software told nothing', async () => {
  const fetched = vi.fn(async () => new Response('{"id": "A0F6FD000030", "name": "Attic"}'));
  vi.stubGlobal('fetch', fetched);
  await finish('unseen', SETUP, null);
  await waitFor(() =>
    expect(expectTrial).toHaveBeenCalledWith({ ip: '192.168.42.1', deviceID: 'A0F6FD000030' })
  );
  expect(fetched).toHaveBeenCalledWith(`${SETUP}/api/info`, expect.anything());
});
