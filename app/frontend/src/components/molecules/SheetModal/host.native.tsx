// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { escapeTop } from '../../../hooks/useEscape';
import { Window } from '../../../ui/Window';
import type { HostProps } from './hostProps';

// The app's layer: a window of its own over the app (host.tsx is the web page's). The
// phone's back goes to the top of the back stack: a page inside the layer first.
export function LayerHost({ visible, onShown, onBack, children }: HostProps): ReactElement {
  return (
    <Window
      visible={visible}
      transparent
      animationType="none"
      // Android puts the layer's window up a frame after it says so: a slide started
      // before would be half over when the layer is first seen.
      onShow={() => {
        requestAnimationFrame(onShown);
      }}
      onRequestClose={() => {
        if (!escapeTop()) onBack();
      }}
    >
      {children}
    </Window>
  );
}
