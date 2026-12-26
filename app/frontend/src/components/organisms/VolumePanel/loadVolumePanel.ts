// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { soon } from '../../../ui/later';
import type { VolumePanel as Panel } from '.';

// The volume panel loads just after the first page, not with it: it starts closed
// (loadVolumePanel.native.ts: the app has it on board).
export const VolumePanel = soon<ComponentProps<typeof Panel>>(async () =>
  import('.').then((m) => ({ default: m.VolumePanel }))
);
