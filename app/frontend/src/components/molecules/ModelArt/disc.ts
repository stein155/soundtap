// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { StyleSheet, type ViewStyle } from 'react-native';
import { liftedDisc } from '../../../ui/palette';
import { useDarkScheme } from '../../../ui/scheme';

const s = StyleSheet.create({
  lifted: {
    backgroundColor: liftedDisc,
    boxShadow: 'inset 0 0 0 1px rgba(255, 255, 255, 0.16)',
  },
});

// The grey disc a speaker's drawing stands on keeps the surface's grey; on the dark theme
// it is a shade lighter with a faint edge, so the lifted drawing stands out (design 31B).
// Goes after the disc's own style.
export function useDrawingDisc(): ViewStyle | null {
  return useDarkScheme() ? s.lifted : null;
}
