// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The hardware and software features Play filters on that a TV lacks or reports differently:
// the manifest lists them as not required, so the one APK also shows up for TVs.
const OPTIONAL_FEATURES = [
  'android.hardware.touchscreen',
  'android.hardware.wifi',
  'android.hardware.screen.portrait',
  'android.software.leanback',
];

// Marks each of them not required in a manifest's uses-feature list, also one that already
// says required, and returns the list.
function makeFeaturesOptional(features) {
  for (const name of OPTIONAL_FEATURES) {
    const feature = features.find((f) => f.$['android:name'] === name);
    if (feature) feature.$['android:required'] = 'false';
    else features.push({ $: { 'android:name': name, 'android:required': 'false' } });
  }
  return features;
}

module.exports = { OPTIONAL_FEATURES, makeFeaturesOptional };
