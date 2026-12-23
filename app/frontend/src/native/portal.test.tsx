// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Text } from 'react-native';
import { Portal, PortalHost, type PortalLayer } from '../ui/portal.native';

function Pages({ inner }: { readonly inner: boolean }): ReactElement {
  const [layer, setLayer] = useState<PortalLayer | null>(null);
  return (
    <>
      <PortalHost onLayer={setLayer} hidden={false} />
      {layer !== null && (
        <>
          <Portal into={layer}>
            <Text>Wi-Fi</Text>
          </Portal>
          {inner && (
            <Portal into={layer}>
              <Text>Networks</Text>
            </Portal>
          )}
        </>
      )}
    </>
  );
}

// The page under an open one stretched beside it, and half of what was free stood above the
// networks (ui/portal.native.tsx).
it('shows only the page opened last, and the one under it once that closes', () => {
  const { rerender } = render(<Pages inner />);
  expect(screen.getByText('Networks')).toBeVisible();
  expect(screen.getByText('Wi-Fi')).not.toBeVisible();
  rerender(<Pages inner={false} />);
  expect(screen.getByText('Wi-Fi')).toBeVisible();
});
