// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, it, expect, vi } from 'vitest';
import { fireEvent, waitFor } from '@testing-library/react';
import { renderWithI18n } from '../../../test/render';
import { room } from '../../../hooks/testFixtures';
import * as multiroom from '../../../lib/api/multiroom';
import { PairAlone } from './PairAlone';

vi.mock('../../../lib/api/multiroom', () => ({ getChannel: vi.fn() }));

const kitchen = room({ id: 'kitchen', name: 'Kitchen' });

describe('PairAlone', () => {
  beforeEach(() => vi.clearAllMocks());

  it('says a half pair plays one side, and opens its Stereo pair page', async () => {
    vi.mocked(multiroom.getChannel).mockResolvedValue('left');
    const onOpen = vi.fn();
    const { findByRole } = renderWithI18n(
      <PairAlone room={kitchen} paired={false} onOpen={onOpen} />
    );
    fireEvent.click(
      await findByRole('button', { name: /Plays only left.*Stereo partner not found/u })
    );
    expect(onOpen).toHaveBeenCalledTimes(1);
  });

  it('says nothing for a stereo speaker', async () => {
    vi.mocked(multiroom.getChannel).mockResolvedValue('stereo');
    const { container } = renderWithI18n(
      <PairAlone room={kitchen} paired={false} onOpen={vi.fn()} />
    );
    await waitFor(() => expect(multiroom.getChannel).toHaveBeenCalled());
    expect(container.textContent).toBe('');
  });

  it('asks nothing of a speaker with its partner, or of one that is away', () => {
    renderWithI18n(<PairAlone room={kitchen} paired onOpen={vi.fn()} />);
    renderWithI18n(
      <PairAlone room={{ ...kitchen, online: false }} paired={false} onOpen={vi.fn()} />
    );
    expect(multiroom.getChannel).not.toHaveBeenCalled();
  });
});
