// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { lazy, type ComponentType } from 'react';
import type { Scenes as Section } from '.';

type Props = Parameters<typeof Section>[0];

function None(): null {
  return null;
}

// The scenes on Home wait for the speaker's answer anyway, so their code need not hold up the
// first page (loadScenes.native.ts: the app has it on board). When it does not come (the speaker
// went away, or was updated under the page) Home does without them rather than go down whole.
export const Scenes = lazy(async (): Promise<{ default: ComponentType<Props> }> =>
  import('.').then(
    (m) => ({ default: m.Scenes }),
    () => ({ default: None })
  )
);
