// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { InstallWizard } from '../../../native/install';
import { expectTrial } from '../../../hooks/trials';
import { soundTapId, type StockSpeaker } from '../../../lib/install/stock';
import type { AppTarget } from './appTarget';

// The question of an untested model opens by itself once the speaker is in the household. One
// that went through setup mode can answer on its own network here, at an address it does not keep:
// its id finds it there. SoundTap tells that id: it is the speaker's serial where it can read one,
// and only else the MAC Bose's software told.
async function expectAt(origin: string, speaker: StockSpeaker | null): Promise<void> {
  const deviceID = (await soundTapId(origin)) || (speaker?.deviceID ?? '');
  expectTrial({ ip: new URL(origin).hostname, deviceID });
}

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
      onDone={(origin, speaker) => {
        void expectAt(origin, speaker);
        onClose();
      }}
    />
  );
}
