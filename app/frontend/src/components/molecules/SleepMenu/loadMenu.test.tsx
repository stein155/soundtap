// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { fireEvent, waitFor } from '@testing-library/react';
import { Text } from 'react-native';
import { expect, it, vi } from 'vitest';
import { NotifyContext } from '../../../hooks/useNotify';
import { renderWithI18n } from '../../../test/render';
import { SleepMenu } from '.';

// A tab left open while someone else updated the speaker, or a phone off the Wi-Fi for a
// moment: the menu's script does not arrive.
vi.mock('./Menu', () => {
  throw new TypeError('Failed to fetch dynamically imported module');
});

// The menu stays drawn once opened. When its script does not come it closes and the page's
// toast says so; the player stays, instead of the whole app giving way to the crash page.
it('closes the sleep timer with a toast when its menu did not arrive', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
  const notify = vi.fn();
  const { getByRole, getByText, queryByRole } = renderWithI18n(
    <NotifyContext.Provider value={notify}>
      <Text>Now playing</Text>
      <SleepMenu light timer={null} onChange={() => undefined} />
    </NotifyContext.Provider>
  );
  fireEvent.click(getByRole('button', { name: 'Sleep timer off' }));
  await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.stringMatching(/reload/iu)));
  expect(getByText('Now playing')).toBeInTheDocument();
  expect(queryByRole('alert')).not.toBeInTheDocument();
  expect(getByRole('button', { name: 'Sleep timer off' })).toHaveAttribute(
    'aria-expanded',
    'false'
  );
});
