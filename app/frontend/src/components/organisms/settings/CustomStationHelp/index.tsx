// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Icon, type IconName } from '../../../atoms/Icon';
import { useI18n, type I18nKey } from '../../../../lib/i18n';
import { useTurn } from '../../../../ui/motion';
import { Tap } from '../../../../ui/Tap';
import {
  asDiv,
  bleed,
  color,
  easeTransform,
  gutter,
  inheritFont,
  leading,
  weight,
} from '../../../../ui/tokens';

// A row across the whole width that folds open: the question, and the reasons under it.
const s = StyleSheet.create({
  details: {
    ...asDiv,
    marginTop: 16,
    marginHorizontal: bleed,
    backgroundColor: color.surface,
    borderTopWidth: 1,
    borderBottomWidth: 1,
    borderStyle: 'solid',
    borderColor: color.borderStrong,
  },
  summary: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 52,
    paddingHorizontal: gutter,
    cursor: 'pointer',
  },
  question: {
    ...inheritFont,
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: '0%',
    fontSize: 15,
    color: color.ink,
  },
  chevron: { ...asDiv, flexShrink: 0, ...easeTransform },
  reasons: {
    ...asDiv,
    borderTopWidth: 1,
    borderStyle: 'solid',
    borderTopColor: color.border,
  },
  reason: {
    ...asDiv,
    flexDirection: 'row',
    gap: 14,
    paddingVertical: 12,
    paddingHorizontal: gutter,
  },
  next: { borderTopWidth: 1, borderStyle: 'solid', borderTopColor: color.border },
  glyph: { ...asDiv, flexShrink: 0, marginTop: 1 },
  text: { ...asDiv, flexShrink: 1 },
  title: { ...inheritFont, fontSize: 14, ...weight(600), color: color.ink },
  why: {
    ...inheritFont,
    marginTop: 2,
    fontSize: 12,
    lineHeight: leading(12, 1.45),
    color: color.ink3,
  },
});

const REASONS: { icon: IconName; title: I18nKey; why: I18nKey[] }[] = [
  { icon: 'linkOff', title: 'customHelpInvalid', why: ['customHelpInvalidWhy'] },
  {
    icon: 'lock',
    title: 'customHelpRestricted',
    why: ['customHelpRestrictedLogin', 'customHelpRestrictedPremium'],
  },
  { icon: 'note', title: 'customHelpIncompatible', why: ['customHelpIncompatibleWhy'] },
  { icon: 'globe', title: 'customHelpGeo', why: ['customHelpGeoWhy'] },
];

// Why a stream from a link may not play, folded away under the form until asked for: one
// row per reason, each with its own icon.
export function CustomStationHelp(): ReactElement {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rotate = useTurn(open ? 180 : 0, 'fast');
  return (
    <View style={s.details}>
      <Tap expanded={open} onPress={() => setOpen((o) => !o)} style={s.summary}>
        <Icon.help
          width={22}
          height={22}
          aria-hidden="true"
          style={{ display: 'block', flexShrink: 0, color: color.ink }}
        />
        <Text style={s.question}>{t('customHelpWhy')}</Text>
        <Animated.View style={[s.chevron, { transform: [{ rotate }] }]}>
          <Icon.chevronDown
            width={18}
            height={18}
            aria-hidden="true"
            style={{ display: 'block', color: color.ink3 }}
          />
        </Animated.View>
      </Tap>
      {open && (
        <View role="list" style={s.reasons}>
          {REASONS.map(({ icon, title, why }, i) => {
            const Glyph = Icon[icon];
            return (
              <View key={title} role="listitem" style={[s.reason, i > 0 && s.next]}>
                <View style={s.glyph}>
                  <Glyph
                    width={22}
                    height={22}
                    aria-hidden="true"
                    style={{ display: 'block', color: color.ink }}
                  />
                </View>
                <View style={s.text}>
                  <Text style={s.title}>{t(title)}</Text>
                  <Text style={s.why}>{why.map((key) => t(key)).join(' ')}</Text>
                </View>
              </View>
            );
          })}
        </View>
      )}
    </View>
  );
}
