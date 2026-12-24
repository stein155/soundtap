// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { InstallWizard } from '../../../native/install';
import { expectTrial } from '../../../hooks/trials';
import type { AppTarget } from './appTarget';

// In the app, the install wizard: over the network, or else through setup mode.
export function AppInstall({
  target,
  onClose,
}: {
  readonly target: AppTarget;
  readonly onClose: () => void;
}): ReactElement {
  return (
    <InstallWizard
      target={target}
      onClose={onClose}
      onDone={() => {
        if (target !== 'unseen')
          expectTrial({ ip: target.ip, deviceID: target.speaker?.deviceID ?? '' });
        onClose();
      }}
    />
  );
}
