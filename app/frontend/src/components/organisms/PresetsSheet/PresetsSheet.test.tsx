// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { PresetsSheet } from '.';
import type { Preset } from '../../../lib/types';
import { room } from '../../../hooks/testFixtures';

// The list as the app has it, on board; the browser tests load it on demand.
vi.mock('./loadPresets', async () => import('./Presets'));

const preset = (slot: number, name: string): Preset => ({
  slot,
  source: 'TUNEIN',
  name,
  tuneInId: `s${slot}`,
  location: '',
  logo: '',
});

const renderSheet = (props: Partial<ComponentProps<typeof PresetsSheet>> = {}) =>
  render(
    <PresetsSheet
      open
      onClose={vi.fn()}
      presets={[preset(1, 'Radio 1'), preset(2, 'Radio 2'), null]}
      player={{ status: 'idle', station: null }}
      loading={false}
      speaker=""
      canStore
      onPlay={vi.fn()}
      saving={null}
      onSave={vi.fn()}
      onStore={vi.fn()}
      favorites={{ items: [], onAdd: vi.fn(), onPlay: vi.fn(), onRemove: vi.fn() }}
      {...props}
    />
  );

// Time stands still: the sheet's entrance would otherwise start or not within a test, by how
// busy the machine is.
beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

// No I18nProvider here, so the labels are the default language's (English).
describe('PresetsSheet', () => {
  it('shows each preset as one plain row, as in Stockholm', () => {
    renderSheet();
    expect(screen.getByText('Radio 1')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Edit Radio/u })).not.toBeInTheDocument();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });

  // One speaker has nowhere to copy to, and a station held for a preset goes on this speaker.
  it('offers to copy the presets once there is another speaker, but not while saving', () => {
    const copy = { name: 'Copy to other speakers' };
    const { unmount } = renderSheet();
    expect(screen.getByText('Radio 1')).toBeInTheDocument();
    expect(screen.queryByRole('button', copy)).not.toBeInTheDocument();
    unmount();
    const saving = renderSheet({ others: [room()], saving: 'Jazz' });
    expect(screen.getByText('Radio 1')).toBeInTheDocument();
    expect(screen.queryByRole('button', copy)).not.toBeInTheDocument();
    saving.unmount();
    renderSheet({ others: [room()] });
    expect(screen.getByRole('button', copy)).toBeInTheDocument();
  });
});
