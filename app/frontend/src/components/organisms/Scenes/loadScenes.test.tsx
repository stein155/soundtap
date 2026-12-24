// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense } from 'react';
import { screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { selectedRoom } from '../../../hooks/testFixtures';
import { renderWithI18n } from '../../../test/render';
import { Scenes } from './loadScenes';

// The speaker went away, or was updated under the page: the script is not there.
vi.mock('.', () => {
  throw new Error('Failed to fetch dynamically imported module');
});

it('leaves the scenes out when their script does not load, and the rest of Home up', async () => {
  renderWithI18n(
    <>
      <Suspense fallback="waiting">
        <Scenes
          selected={selectedRoom()}
          playback={{ playScene: vi.fn(), startingScene: '' }}
          notify={vi.fn()}
          onOpen={vi.fn()}
        />
      </Suspense>
      <p>The rest</p>
    </>
  );
  await waitFor(() => expect(screen.queryByText('waiting')).not.toBeInTheDocument());
  expect(screen.getByText('The rest')).toBeInTheDocument();
});
