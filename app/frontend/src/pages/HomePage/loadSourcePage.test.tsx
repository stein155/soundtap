// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense, type ComponentProps } from 'react';
import { Text } from 'react-native';
import { expect, it, vi } from 'vitest';
import { renderWithI18n } from '../../test/render';
import { SourcePage } from './loadSourcePage';

// A tab left open while someone else updated the speaker asks for the script of the version it
// was loaded with, which the speaker no longer has.
vi.mock('./SourcePage', () => {
  throw new TypeError('Failed to fetch dynamically imported module');
});

// Settings, the search and the recent list come with this page. When its script does not arrive
// the page says so in its own place, with a way to load the new one: the rest of the screen
// stays, instead of the whole app giving way to the crash page.
it('keeps a page whose script did not arrive to its own place', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
  // The page never gets as far as reading them.
  // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- no props needed
  const props = {} as ComponentProps<typeof SourcePage>;
  const { findByRole, getByText } = renderWithI18n(
    <>
      <Text>Now playing</Text>
      <Suspense fallback={null}>
        <SourcePage {...props} />
      </Suspense>
    </>
  );
  expect(await findByRole('button', { name: 'Reload now' })).toBeInTheDocument();
  expect(getByText('Now playing')).toBeInTheDocument();
});
