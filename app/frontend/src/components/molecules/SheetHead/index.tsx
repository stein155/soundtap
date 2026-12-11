// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Grip } from '../../atoms/Grip';
import { Icon } from '../../atoms/Icon';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { asDiv, color, inheritFont, weight } from '../../../ui/tokens';

const s = StyleSheet.create({
  head: {
    ...asDiv,
    position: 'relative',
    flexShrink: 0,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    height: 52,
  },
  rule: { borderBottomWidth: 1, borderStyle: 'solid', borderColor: color.border },
  title: { ...inheritFont, ...weight(700), fontSize: 15, letterSpacing: 0.5, color: color.ink },
  x: {
    position: 'absolute',
    right: 6,
    top: 4,
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    cursor: 'pointer',
  },
});

// A sheet from the bottom's top: its grip, its title in the middle and an X at the right.
export function SheetHead({
  title,
  onClose,
  rule = false,
}: {
  readonly title: string;
  readonly onClose: () => void;
  // A line under it, where a list does not start right away.
  readonly rule?: boolean;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <Grip />
      <View style={[s.head, rule && s.rule]}>
        <Text role="heading" aria-level={2} style={s.title}>
          {title}
        </Text>
        <Tap label={t('close')} onPress={onClose} style={s.x}>
          <Icon.close
            width={22}
            height={22}
            strokeWidth={2}
            style={{ display: 'block', color: color.ink }}
          />
        </Tap>
      </View>
    </>
  );
}
