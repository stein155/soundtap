// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy, type ComponentType } from 'react';
import type { TrialSheet as Sheet } from '../../components/organisms/TrialSheet';

type Props = Parameters<typeof Sheet>[0];

function None(): null {
  return null;
}

// Only a speaker on trial asks its question, so it loads with the first one that does, not with
// the home page (loadTrialSheet.native.ts: the app has it on board). When its script does not
// come (a tab left open while the speaker was updated) the question waits for the next load
// rather than take the whole page down.
export const TrialSheet = lazy(async (): Promise<{ default: ComponentType<Props> }> =>
  import('../../components/organisms/TrialSheet').then(
    (m) => ({ default: m.TrialSheet }),
    () => ({ default: None })
  )
);
