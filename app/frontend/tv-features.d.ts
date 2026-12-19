// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

export interface UsesFeature {
  $: { 'android:name': string; 'android:required'?: string };
}
export const OPTIONAL_FEATURES: readonly string[];
export function makeFeaturesOptional(features: UsesFeature[]): UsesFeature[];
