// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { soon } from '../../../ui/later';
import type { PresetsProps } from './Presets';

// The presets load just after the first page, so it shows sooner and they are there when their
// sheet opens (loadPresets.native.ts: the app has them on board).
export const Presets = soon<PresetsProps>(async () =>
  import('./Presets').then((m) => ({ default: m.Presets }))
);
