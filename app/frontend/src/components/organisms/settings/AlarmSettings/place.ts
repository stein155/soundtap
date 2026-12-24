// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { Preset } from '../../../../lib/types';

// The speaker an alarm is on, as every page about one needs it.
export interface Place {
  readonly speaker: string;
  readonly name: string;
  readonly presets: readonly (Preset | null)[];
}
