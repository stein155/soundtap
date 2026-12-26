// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ComponentProps } from 'react';
import { soon } from '../../ui/later';
import type { PlayerLayers as Layers } from './PlayerLayers';

// The player's sheets (presets, speakers, group, now playing) load just after the first page,
// not with it: all of them start closed (loadPlayerLayers.native.ts: the app has them on board).
export const PlayerLayers = soon<ComponentProps<typeof Layers>>(async () =>
  import('./PlayerLayers').then((m) => ({ default: m.PlayerLayers }))
);
