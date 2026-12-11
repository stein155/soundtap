// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { color } from '../../../ui/tokens';

const s = StyleSheet.create({
  grip: {
    width: 36,
    height: 4,
    marginTop: 8,
    marginBottom: 2,
    marginHorizontal: 'auto',
    borderRadius: 2,
    backgroundColor: color.grip,
  },
});

// The short bar on top of a sheet from the bottom: it can be swiped down.
export function Grip(): ReactElement {
  return <View aria-hidden style={s.grip} />;
}
