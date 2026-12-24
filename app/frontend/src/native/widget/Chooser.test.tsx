// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { getDevices } from '../../lib/api';
import Chooser from './Chooser';
import { chooseSpeaker, chosenSpeaker } from './store';
import { ready, refresh } from './update';

// The page that asks which speaker a widget is for.
vi.mock('./store', () => ({
  chosenSpeaker: vi.fn(async () => Promise.resolve('')),
  chooseSpeaker: vi.fn(async () => Promise.resolve()),
}));
vi.mock('./update', () => ({
  ready: vi.fn(),
  redraw: vi.fn(async () => Promise.resolve()),
  refresh: vi.fn(async () => Promise.resolve()),
}));
vi.mock('../../lib/api', async (web) => ({ ...(await web<object>()), getDevices: vi.fn() }));
vi.mock('../../shell/boot', () => ({ useBoot: () => true }));

const speaker = (id: string, name: string, model: string, self = false) => ({
  id,
  name,
  model,
  self,
  ip: '',
  online: true,
});
const setResult = vi.fn();
const open = () =>
  render(
    <Chooser
      widgetInfo={{
        widgetName: 'Player',
        widgetId: 7,
        width: 373,
        height: 90,
        screenInfo: {
          screenHeightDp: 900,
          screenWidthDp: 411,
          density: 2.6,
          densityDpi: 420,
          fontScale: 1,
        },
      }}
      setResult={setResult}
      renderWidget={() => undefined}
    />
  );

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  vi.mocked(ready).mockResolvedValue({ t: (key) => key, found: true });
  vi.mocked(getDevices).mockResolvedValue([
    speaker('a', 'Kitchen', 'SoundTouch 20', true),
    speaker('b', 'Attic', 'SoundTouch Wireless Link Adapter'),
  ]);
});

describe('the speaker of a widget', () => {
  it('is the one last used in the app, until one is chosen', async () => {
    localStorage.setItem('soundtap.device', 'a');
    open();
    expect(await screen.findByRole('radio', { name: /^Kitchen/u })).toBeChecked();
    expect(screen.getByRole('radio', { name: /^Attic/u })).not.toBeChecked();
    expect(screen.getByText('SoundTouch 20')).toBeInTheDocument();
    expect(screen.getByText('Wireless Link Adapter')).toBeInTheDocument();
  });

  it('is kept on a tap, and the widget then placed and filled', async () => {
    open();
    fireEvent.click(await screen.findByRole('radio', { name: /^Attic/u }));
    await waitFor(() => expect(refresh).toHaveBeenCalledWith('b'));
    expect(chooseSpeaker).toHaveBeenCalledWith(7, 'b');
    expect(setResult).toHaveBeenCalledWith('ok');
  });

  it('is marked when the page is opened again', async () => {
    vi.mocked(chosenSpeaker).mockResolvedValueOnce('b');
    open();
    await waitFor(() => expect(screen.getByRole('radio', { name: /^Attic/u })).toBeChecked());
    expect(screen.getByRole('radio', { name: /^Kitchen/u })).not.toBeChecked();
  });

  it('can be asked for again when the speakers do not answer', async () => {
    vi.mocked(getDevices).mockRejectedValueOnce(new Error('away'));
    open();
    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('radio', { name: /^Kitchen/u })).toBeInTheDocument();
  });

  it('waits for the app when that never found one', async () => {
    vi.mocked(ready).mockResolvedValue({ t: (key) => key, found: false });
    open();
    expect(await screen.findByText('Open SoundTap to find your speakers')).toBeInTheDocument();
  });
});
