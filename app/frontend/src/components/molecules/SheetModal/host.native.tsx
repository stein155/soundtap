// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Modal } from 'react-native';
import { escapeTop } from '../../../hooks/useEscape';
import type { HostProps } from './hostProps';

// The app's layer: a window of its own over the app (host.tsx is the web page's). The
// phone's back goes to the top of the back stack: a page inside the layer first.
export function LayerHost({ visible, onShown, onBack, children }: HostProps): ReactElement {
  return (
    <Modal
      visible={visible}
      transparent
      animationType="none"
      statusBarTranslucent
      navigationBarTranslucent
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
    </Modal>
  );
}
