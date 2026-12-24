// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement, ReactNode } from 'react';
import { ScrollView, Text, View } from 'react-native';
import { Icon } from '../../atoms/Icon';
import { Art, artLook } from '../Art';
import { useI18n } from '../../../lib/i18n';
import { Tap } from '../../../ui/Tap';
import { isTV } from '../../../ui/tv';
import { color, noLayer, noScrollbar } from '../../../ui/tokens';
import { useRailArrows } from './Arrows';
import { r } from './look';

const chevron = {
  width: 16,
  height: 16,
  strokeWidth: 2,
  style: { display: 'block', color: color.ink3 },
} as const;

// A section's bar with its title, which names what follows (nativeID); with onPress the whole
// bar opens it, the chevron at its end; with an action, a button in words at its end does it.
export function SectionRow({
  id,
  title,
  ribbon = false,
  onPress,
  action,
}: {
  readonly id?: string;
  readonly title: string;
  readonly ribbon?: boolean;
  readonly onPress?: () => void;
  readonly action?: { readonly label: string; readonly onPress: () => void };
}): ReactElement {
  const style = [r.row, ribbon && r.ribbonRow, action && r.spread];
  if (!onPress)
    return (
      <View style={style}>
        <Text role="heading" aria-level={2} nativeID={id} style={r.rowText}>
          {title}
        </Text>
        {action && (
          <Tap onPress={action.onPress} style={r.action} pressedStyle={r.actionPressed}>
            <Text style={r.actionText}>{action.label}</Text>
          </Tap>
        )}
      </View>
    );
  return (
    <View role="heading" aria-level={2} nativeID={id}>
      <Tap onPress={onPress} style={[style, r.link]}>
        <Text style={r.rowText}>{title}</Text>
        <Icon.chevron {...chevron} />
      </Tap>
    </View>
  );
}

// A row of cards that scrolls sideways, named by its heading.
export function Rail({
  labelledBy,
  label,
  ribbon = false,
  children,
}: {
  readonly labelledBy?: string;
  readonly label?: string;
  readonly ribbon?: boolean;
  readonly children: ReactNode;
}): ReactElement {
  const { wrap, scroll, arrows } = useRailArrows();
  return (
    <View {...wrap} style={r.wrap}>
      <ScrollView
        {...scroll}
        horizontal
        showsHorizontalScrollIndicator={false}
        style={[r.rail, noLayer, noScrollbar]}
        contentContainerStyle={noLayer}
      >
        <View
          role="list"
          aria-labelledby={labelledBy}
          aria-label={label}
          style={[r.railIn, ribbon && r.ribbonRail]}
        >
          {children}
        </View>
      </ScrollView>
      {arrows}
    </View>
  );
}

export type CardSize = 'home' | 'ribbon' | 'round' | 'cover';

// A tile: the artwork with its name and a second line under it. A tap opens or plays it, a
// long press does what else it offers; `more` is the same for the keyboard, a ⋯ only it finds.
export function Card({
  name,
  sub,
  src,
  size = 'home',
  onPress,
  onLongPress,
  more: given,
}: {
  readonly name: string;
  readonly sub?: string | undefined;
  readonly src?: string | null | undefined;
  readonly size?: CardSize;
  readonly onPress: () => void;
  readonly onLongPress?: (() => void) | undefined;
  readonly more?: { readonly label: string; readonly onPress: () => void } | undefined;
}): ReactElement {
  const { t } = useI18n();
  const look = {
    home: artLook.card,
    ribbon: artLook.ribbon,
    round: artLook.round,
    cover: artLook.cover,
  }[size];
  // A remote cannot hold a tile, so on a TV its long press is the ⋯ too.
  const more =
    given ??
    (isTV() && onLongPress ? { label: t('moreFor', { name }), onPress: onLongPress } : undefined);
  return (
    <View
      role="listitem"
      style={[
        r.card,
        size === 'ribbon' && r.small,
        size === 'round' && r.round,
        size === 'cover' && r.cover,
      ]}
    >
      <Tap
        onPress={onPress}
        onLongPress={onLongPress}
        style={r.play}
        pressedStyle={r.pressed}
        tvFocus="tile"
      >
        <Art src={src} name={name} look={look} />
        <View style={[r.label, size !== 'home' && r.smallLabel]}>
          <Text
            numberOfLines={1}
            style={[r.name, ['round', 'cover'].includes(size) && r.roundName]}
          >
            {name}
          </Text>
          {Boolean(sub) && (
            <Text numberOfLines={1} style={[r.sub, size === 'round' && r.roundName]}>
              {sub}
            </Text>
          )}
        </View>
      </Tap>
      {more && (
        <Tap
          label={more.label}
          popup="dialog"
          onPress={more.onPress}
          style={r.more}
          focusStyle={r.shown}
        >
          <Icon.dots width={18} height={18} style={{ display: 'block', color: color.ink2 }} />
        </Tap>
      )}
    </View>
  );
}
