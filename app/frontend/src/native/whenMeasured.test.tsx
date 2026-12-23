// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { createContext, type ReactNode } from 'react';
import { Text } from 'react-native';
import { expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { startInsets } from '../ui/startInsets';
import { whenMeasured } from './whenMeasured';

const phone = vi.hoisted(() => ({
  insets: null as { top: number; bottom: number } | null,
}));
vi.mock('react-native-safe-area-context', () => {
  const Insets = createContext<typeof phone.insets>(null);
  return {
    initialWindowMetrics: null,
    SafeAreaInsetsContext: Insets,
    SafeAreaProvider: ({ children }: { readonly children: ReactNode }) => (
      <Insets.Provider value={phone.insets}>{children}</Insets.Provider>
    ),
  };
});

// A tap on a widget starts the app's code without a screen. Opened after that, the app stood
// under the notch: its tokens had been read with no status bar.
it('reads a screen’s code only once the phone’s insets are known', async () => {
  const load = vi.fn(async () =>
    Promise.resolve({ default: () => <Text>{`top ${String(startInsets()?.top)}`}</Text> })
  );
  const Screen = whenMeasured(load);
  const { rerender } = render(<Screen />);
  expect(load).not.toHaveBeenCalled();
  phone.insets = { top: 52, bottom: 24 };
  await act(async () => {
    rerender(<Screen key="measured" />);
    return Promise.resolve();
  });
  expect(await screen.findByText('top 52')).toBeInTheDocument();
});
