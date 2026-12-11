// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { Button } from '../../atoms/Button';
import { useEscape } from '../../../hooks/useEscape';
import { useI18n } from '../../../lib/i18n';
import { useEnter } from '../../../ui/motion';
import { reload } from '../../../ui/reload';
import { paragraph } from '../../../ui/roles';
import {
  asDiv,
  asTextBlock,
  color,
  inheritFont,
  leading,
  noOutline,
  safeTop,
  shadowLg,
  weight,
} from '../../../ui/tokens';
import { useCardFocus } from './focus';

const s = StyleSheet.create({
  // The home page under the card, faded: what it shows is from before the speaker went.
  // The bar above it stays as it is.
  dim: {
    position: 'absolute',
    top: safeTop(56),
    right: 0,
    bottom: 0,
    left: 0,
    backgroundColor: color.bg,
    opacity: 0.55,
    pointerEvents: 'auto',
  },
  card: {
    ...asDiv,
    ...shadowLg,
    position: 'absolute',
    top: safeTop(68),
    right: 16,
    left: 16,
    paddingTop: 18,
    paddingHorizontal: 18,
    paddingBottom: 16,
    borderRadius: 14,
    backgroundColor: color.surface,
    pointerEvents: 'auto',
  },
  title: {
    ...asTextBlock,
    ...inheritFont,
    ...weight(700),
    fontSize: 16,
    color: color.ink,
  },
  text: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 6,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.ink3,
  },
  actions: { ...asDiv, gap: 8, marginTop: 16 },
  other: { width: '100%' },
});

const clock = (at: number, lang: string): string =>
  new Intl.DateTimeFormat(lang, { hour: 'numeric', minute: '2-digit' }).format(new Date(at));

interface Props {
  readonly name: string;
  // When the speaker last answered: what the page under the card shows is from then.
  readonly since: number;
  // Away with the card until the speaker is lost again (the banner stays meanwhile).
  readonly onClose: () => void;
  // Another speaker to control instead (the speakers sheet).
  readonly onOther: () => void;
}

// What the home page shows once the speaker it controls has not answered for a while, as
// the design's "Speaker weg" (23B): a card over the faded home page, that the speaker does
// not answer and what the page shows is from before, a try now and a way to another speaker.
// The page keeps trying by itself and the card goes once the speaker answers; Escape, or
// the phone's back, leaves it for the banner.
export function OfflineCard({ name, since, onClose, onOther }: Props): ReactElement {
  const { t, lang } = useI18n();
  const card = useCardFocus(true);
  useEscape(true, onClose);
  const popIn = useEnter({ opacity: 0, translateY: -8 }, 'base');
  const title = t('offlineNamed', { name });
  return (
    <>
      <View aria-hidden style={s.dim} />
      <Animated.View style={[s.card, popIn]}>
        <View ref={card} tabIndex={-1} role="alertdialog" aria-label={title} style={noOutline}>
          <Text role="heading" aria-level={2} style={s.title}>
            {title}
          </Text>
          <Text {...paragraph} style={s.text}>
            {t('offlineSince', { time: clock(since, lang) })}
          </Text>
          <View style={s.actions}>
            <Button variant="stockholm" onPress={reload}>
              {t('offlineRetry')}
            </Button>
            <Button variant="ghost" style={s.other} onPress={onOther}>
              {t('offlineOther')}
            </Button>
          </View>
        </View>
      </Animated.View>
    </>
  );
}
