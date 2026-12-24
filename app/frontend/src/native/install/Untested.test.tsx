// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import type { StockSpeaker } from '../../lib/install/stock';
import { renderWithI18n, screen } from '../../test/render';
import { installT } from './messages';
import { useSubject } from './Untested';

const speaker = (type: string, untested?: boolean): StockSpeaker => ({
  name: type,
  type,
  deviceID: 'A0F6FD000001',
  untested,
});
const run = vi.fn();
function Wizard({ seen, told }: Record<'seen' | 'told', StockSpeaker | null>) {
  const { note, ask, sheet } = useSubject(seen, told, installT('en'), run);
  return (
    <>
      <p>{note ?? 'tested'}</p>
      <button type="button" onClick={ask}>
        start
      </button>
      {sheet}
    </>
  );
}
async function start(seen: StockSpeaker | null, told: StockSpeaker | null) {
  run.mockClear();
  renderWithI18n(<Wizard seen={seen} told={told} />);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'start' }));
  return user;
}

it('starts at once on a tested model', async () => {
  const ten = speaker('SoundTouch 10');
  await start(ten, null);
  expect(screen.getByText('tested')).toBeInTheDocument();
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(run).toHaveBeenCalledWith(ten);
});

it('asks once more on a model that setup mode shows to be untested', async () => {
  const thirty = speaker('SoundTouch 30', true);
  const user = await start(null, thirty);
  const sure = await screen.findByRole('dialog', { name: 'Not tested on this model yet' });
  expect(sure).toHaveTextContent('SoundTap has not been tested on this model yet.');
  expect(run).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'Install anyway' }));
  expect(run).toHaveBeenCalledWith(thirty);
});

// Neither the search nor setup mode told the model: it can be one of the untested ones.
it('asks once more when the model is unknown, and names the untested ones', async () => {
  const user = await start(null, null);
  const sure = await screen.findByRole('dialog', { name: 'Not tested on every model yet' });
  expect(sure).toHaveTextContent('If this is a SoundTouch 20 Series III or a SoundTouch 30');
  expect(sure).toHaveTextContent('goes back to Bose’s software by itself');
  expect(run).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'Install anyway' }));
  expect(run).toHaveBeenCalledWith(null);
});
