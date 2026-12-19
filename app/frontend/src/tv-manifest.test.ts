// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { describe, expect, it } from 'vitest';
import { OPTIONAL_FEATURES, makeFeaturesOptional } from '../tv-features';

describe('Android TV manifest', () => {
  it('makes Play hardware filters optional, even when a feature was already required', () => {
    const features = makeFeaturesOptional([
      { $: { 'android:name': 'android.hardware.touchscreen', 'android:required': 'true' } },
    ]);
    const required = features.map((f) => [f.$['android:name'], f.$['android:required']]);
    expect(required).toEqual(OPTIONAL_FEATURES.map((name) => [name, 'false']));
  });
});
