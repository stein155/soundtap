// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, View } from 'react-native';
import { Icon } from '../Icon';
import { asDiv, color, fadeColours, radius, radiusSm } from '../../../ui/tokens';

const s = StyleSheet.create({
  box: {
    ...asDiv,
    width: 22,
    height: 22,
    flexShrink: 0,
    marginTop: 1,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radius,
    borderWidth: 2,
    borderStyle: 'solid',
    borderColor: color.surface3,
    backgroundColor: color.bg,
    ...fadeColours,
  },
  strong: {
    width: 20,
    height: 20,
    marginTop: 0,
    borderRadius: radiusSm,
    borderColor: color.ink3,
    backgroundColor: 'transparent',
  },
  checked: { backgroundColor: color.accentFill, borderColor: color.accentFill },
});

// The visual checkbox square. It is decoration: the row around it carries
// role="checkbox" and aria-checked, so the whole row is the target. `strong` draws the
// empty box darker, for a list where it is the only control.
export function Checkbox({
  checked,
  strong,
}: {
  readonly checked: boolean;
  readonly strong?: boolean | undefined;
}): ReactElement {
  return (
    <View aria-hidden style={[s.box, strong === true && s.strong, checked && s.checked]}>
      {checked && (
        <Icon.check
          width={14}
          height={14}
          style={{ display: 'block', color: color.onAccentFill }}
        />
      )}
    </View>
  );
}
