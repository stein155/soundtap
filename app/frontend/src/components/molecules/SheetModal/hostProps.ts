// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode } from 'react';

// What a layer's host (host.tsx, host.native.tsx) is given.
export interface HostProps {
  readonly visible: boolean;
  // Called once the layer is on the screen, for its entrance to start from there.
  readonly onShown: () => void;
  // The device's back, where it comes to the layer itself (the app's).
  readonly onBack: () => void;
  readonly children: ReactNode;
}
