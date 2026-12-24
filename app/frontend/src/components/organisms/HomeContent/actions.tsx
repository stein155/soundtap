// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactNode, ReactElement } from 'react';
import { Text, View } from 'react-native';
import { Grip } from '../../atoms/Grip';
import { Icon } from '../../atoms/Icon';
import { Art, artLook } from '../../molecules/Art';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { color } from '../../../ui/tokens';
import { glyph, rl } from './look';

// The parts of a sheet with what can be done with one thing on Home: what it is about, and a
// row for each action.
export function ActionsHead({
  src,
  name,
  sub,
  onClose,
}: {
  readonly src: string | null;
  readonly name: string;
  readonly sub: string;
  readonly onClose: () => void;
}): ReactElement {
  const { t } = useI18n();
  return (
    <>
      <Grip />
      <View style={rl.head}>
        <Art src={src} name={name} look={artLook.row} />
        <View style={rl.headText}>
          <Text numberOfLines={1} role="heading" aria-level={2} style={rl.title}>
            {name}
          </Text>
          <Text style={rl.sub}>{sub}</Text>
        </View>
        <Tap label={t('close')} onPress={onClose} style={rl.close} pressedStyle={rl.dim}>
          <Icon.close {...glyph(22, color.ink)} />
        </Tap>
      </View>
    </>
  );
}

export function Action({
  icon,
  danger,
  more,
  onPress,
  children,
}: {
  readonly icon: (c: string) => ReactNode;
  readonly danger?: boolean;
  readonly more?: boolean;
  readonly onPress: () => void;
  readonly children: string;
}): ReactElement {
  const ink = danger === true ? color.danger : color.ink;
  return (
    <Tap onPress={onPress} style={rl.action} pressedStyle={rl.pressed} focusStyle={rl.inside}>
      {icon(ink)}
      <Text style={[rl.actionText, danger === true && rl.danger]}>{children}</Text>
      {more === true && <Icon.chevron aria-hidden="true" {...glyph(18, color.ink3)} />}
    </Tap>
  );
}
