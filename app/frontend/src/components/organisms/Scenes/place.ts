// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { TranslateFn } from '../../../lib/i18n';
import type { Scene } from '../../../lib/types';

// Which page about a scene is open: one to change (null: a new one), or the presets one can go
// on, right after it was made or later.
export type ScenePlace =
  | { readonly kind: 'edit'; readonly scene: Scene | null }
  | { readonly kind: 'preset'; readonly scene: Scene; readonly made: boolean };

// What that page calls itself.
export function sceneTitle(place: ScenePlace, t: TranslateFn): string {
  if (place.kind === 'edit') return t(place.scene ? 'alarmChange' : 'sceneMake');
  return t(place.made ? 'sceneSaved' : 'presetPut');
}
