// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import type { StyleProp, ViewStyle } from 'react-native';
import { Tap } from '../../../ui/Tap';
import { isTV } from '../../../ui/tv';
import { color } from '../../../ui/tokens';
import { Icon } from '../Icon';

// What a long press does, as a ⋯ button beside the row, for a remote: its D-pad cannot hold
// a button down. Only drawn on a TV (ui/tv.ts), and only where a hold does something.
export function HoldKey({
  label,
  onPress,
  style,
}: {
  readonly label: string;
  readonly onPress: (() => void) | undefined;
  readonly style: StyleProp<ViewStyle>;
}): ReactElement | null {
  if (!isTV() || onPress === undefined) return null;
  return (
    <Tap label={label} popup="dialog" onPress={onPress} style={style}>
      <Icon.dots width={18} height={18} style={{ display: 'block', color: color.ink3 }} />
    </Tap>
  );
}
