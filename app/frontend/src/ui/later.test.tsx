// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Component, StrictMode, Suspense, type ReactElement, type ReactNode } from 'react';
import { Text } from 'react-native';
import { expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { later } from './later';

// eslint-disable-next-line react/require-optimization -- a boundary must not skip its children's renders
class Caught extends Component<{ readonly children: ReactNode }, { error: string }> {
  public override state = { error: '' };

  public static getDerivedStateFromError(error: Error): { error: string } {
    return { error: error.message };
  }

  public override render(): ReactNode {
    const { error } = this.state;
    const { children } = this.props;
    return error === '' ? children : <Text>crash: {error}</Text>;
  }
}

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
  await act(async () => Promise.resolve()); // closed: the next opening comes after
  render(page);
  expect(await screen.findByText('Keuken')).toBeInTheDocument();
  expect(load).toHaveBeenCalledTimes(2);
});

it('lets a part that breaks while drawing reach the crash screen', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
  function Broken(): ReactElement {
    throw new Error('Rooms broke');
  }
  const Part = later(async () => Promise.resolve({ default: Broken }));
  render(
    <Caught>
      <Suspense fallback={null}>
        <Part />
      </Suspense>
    </Caught>
  );
  expect(await screen.findByText('crash: Rooms broke')).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

it('fetches a part that did not arrive once per opening, also when drawn twice to check', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
  const load = vi
    .fn<() => Promise<{ default: typeof Rooms }>>()
    .mockRejectedValue(new TypeError('Failed to fetch dynamically imported module'));
  const Part = later(load);
  const page = (n: number) => (
    <StrictMode>
      <Text>Dock {n}</Text>
      <Suspense fallback={null}>
        <Part name="Keuken" />
      </Suspense>
    </StrictMode>
  );
  const { rerender } = render(page(0));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  await act(async () => Promise.resolve());
  rerender(page(1));
  await screen.findByText('Dock 1');
  rerender(page(2));
  expect(await screen.findByText('Dock 2')).toBeInTheDocument();
  expect(screen.getByRole('alert')).toBeInTheDocument();
  expect(load).toHaveBeenCalledTimes(1);
});
