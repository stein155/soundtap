// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it, vi } from 'vitest';
import { renderWithI18n } from '../../../test/render';
import { room, selectedRoom } from '../../../hooks/testFixtures';
import { getChannel } from '../../../lib/api/multiroom';
import { Speakers } from './Speakers';

vi.mock('../../../lib/api/multiroom', () => ({ getChannel: vi.fn() }));

describe('Speakers with half of a pair that leads another speaker', () => {
  // Woonkamer plays left, its partner is gone, and Keuken still plays along with it. Keuken
  // counted as its partner, and nothing said Woonkamer played only one side.
  it('says the half plays one side', async () => {
    vi.mocked(getChannel).mockImplementation(async (speaker) =>
      speaker === 'woonkamer' ? 'left' : 'stereo'
    );
    const woonkamer = room({ id: 'woonkamer', name: 'Woonkamer' });
    const keuken = room({ id: 'keuken', name: 'Keuken', linkedTo: 'woonkamer' });
    const view = renderWithI18n(
      <Speakers
        close={vi.fn()}
        selected={selectedRoom({ rooms: [woonkamer, keuken], lead: woonkamer })}
        playback={{ roomPower: vi.fn(), setSource: vi.fn() }}
        onSettings={vi.fn()}
        onGroup={vi.fn()}
      />
    );
    expect(await view.findByText('Plays only left')).toBeTruthy();
  });
});
