// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useKeepAwake } from 'expo-keep-awake';

// While it shows, the phone does not lock itself: a locked phone stops the app, and with it
// the package on its way to the speaker. Apart from the pieces the web page draws too (parts).
export function StayAwake(): null {
  useKeepAwake(undefined, { suppressDeactivateWarnings: true });
  return null;
}
