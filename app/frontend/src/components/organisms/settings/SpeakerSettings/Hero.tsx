// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Icon } from '../../../atoms/Icon';
import { ModelArt } from '../../../molecules/ModelArt';
import { useDrawingDisc } from '../../../molecules/ModelArt/disc';
import { Tap } from '../../../../ui/Tap';
import {
  asDiv,
  bleed,
  color,
  css,
  ellipsis,
  gutter,
  inheritFont,
  leading,
  noWrap,
  weight,
  wrapAnywhere,
} from '../../../../ui/tokens';

// The speaker at the top of its page, as the installer's model head: its drawing on the
// grey disc, its name large, model and version under it, a pencil that says the row
// renames it.
const s = StyleSheet.create({
  hero: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    width: css('calc(100% + 2 * var(--page-gutter, 0px))'),
    marginHorizontal: bleed,
    paddingTop: 4,
    paddingHorizontal: gutter,
    paddingBottom: 20,
    backgroundColor: color.surface,
    cursor: 'pointer',
  },
  disc: {
    ...asDiv,
    width: 72,
    height: 72,
    padding: 9,
    flexShrink: 0,
    borderRadius: 999,
    backgroundColor: color.surface2,
  },
  drawing: { width: '100%', height: '100%' },
  text: {
    ...asDiv,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    minWidth: 0,
    flexDirection: 'column',
    gap: 3,
  },
  name: {
    ...inheritFont,
    ...noWrap,
    ...ellipsis,
    overflow: 'hidden',
    fontSize: 22,
    ...weight(600),
    letterSpacing: 22 * -0.018,
    color: color.ink,
  },
  // The model and versions start on separate lines and can wrap on narrow screens.
  meta: { ...asDiv, flexDirection: 'column' },
  line: {
    ...inheritFont,
    ...wrapAnywhere,
    fontSize: 12,
    lineHeight: leading(12, 1.45),
    color: color.ink3,
  },
  pencil: {
    ...asDiv,
    width: 44,
    height: 44,
    flexShrink: 0,
    alignItems: 'center',
    justifyContent: 'center',
  },
});

export function Hero({
  label,
  name,
  model,
  lines,
  onPress,
}: {
  readonly label: string;
  readonly name: string;
  readonly model: string;
  // Model and version, each on its own line; an empty one is left out.
  readonly lines: readonly string[];
  readonly onPress: () => void;
}): ReactElement {
  const lift = useDrawingDisc();
  return (
    <Tap label={label} onPress={onPress} style={s.hero}>
      <View aria-hidden style={[s.disc, lift]}>
        <View style={s.drawing}>
          <ModelArt model={model} />
        </View>
      </View>
      <View style={s.text}>
        <Text numberOfLines={1} style={s.name}>
          {name}
        </Text>
        <View style={s.meta}>
          {lines
            .filter((line) => line !== '')
            .map((line) => (
              <Text key={line} style={s.line}>
                {line}
              </Text>
            ))}
        </View>
      </View>
      <View aria-hidden style={s.pencil}>
        <Icon.pencil width={20} height={20} style={{ display: 'block', color: color.ink2 }} />
      </View>
    </Tap>
  );
}
