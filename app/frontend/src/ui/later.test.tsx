// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Suspense } from 'react';
import { Text } from 'react-native';
import { expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { later } from './later';

function Rooms({ name }: { readonly name: string }) {
  return <Text>{name}</Text>;
}

it('keeps a part that did not arrive to its own place, and fetches it again when opened again', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
  const load = vi
    .fn<() => Promise<{ default: typeof Rooms }>>()
    .mockRejectedValueOnce(new TypeError('Failed to fetch dynamically imported module'))
    .mockResolvedValue({ default: Rooms });
  const Part = later(load);
  const page = (
    <>
      <Text>Dock</Text>
      <Suspense fallback={null}>
        <Part name="Keuken" />
      </Suspense>
    </>
  );
  const { unmount } = render(page);
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.getByText('Dock')).toBeInTheDocument();
  unmount();
  render(page);
  expect(await screen.findByText('Keuken')).toBeInTheDocument();
  expect(load).toHaveBeenCalledTimes(2);
});
