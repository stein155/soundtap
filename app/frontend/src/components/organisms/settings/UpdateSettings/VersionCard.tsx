// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useId, useState, type ReactNode, type ReactElement } from 'react';
import { TextButton } from '../../../atoms/TextButton';
import { useI18n } from '../../../../lib/i18n';
import { ReleaseNotes } from './ReleaseNotes';
import { Animated, StyleSheet, Text, View } from 'react-native';
import { useBreathe, useEnter } from '../../../../ui/motion';
import { placed } from '../../../../ui/placed';
import { PageBoxesContext, usePageBox } from '../../../../ui/pageSlot';
import { paragraph } from '../../../../ui/roles';
import {
  asDiv,
  color,
  contrastEdge,
  inheritFont,
  radius,
  readerOnly,
  weight,
  wrapAnywhere,
} from '../../../../ui/tokens';

// A version on a white card; one on offer is outlined in ink, and edged for high contrast.
const s = StyleSheet.create({
  card: {
    ...asDiv,
    flexDirection: 'column',
    alignItems: 'flex-start',
    padding: 16,
    borderRadius: radius,
    backgroundColor: color.surface,
    boxShadow: `inset 0 0 0 1px ${color.border}`,
  },
  offer: { boxShadow: `inset 0 0 0 2px ${color.ink}`, ...contrastEdge(2) },
  kicker: {
    ...inheritFont,
    fontSize: 12,
    ...weight(700),
    letterSpacing: 0.5,
    textTransform: 'uppercase',
    color: color.ink3,
  },
  title: {
    ...inheritFont,
    ...wrapAnywhere,
    marginTop: 6,
    fontSize: 18,
    ...weight(600),
    color: color.ink,
  },
  meta: { ...inheritFont, marginTop: 4, fontSize: 13, color: color.ink3 },
  more: { marginTop: 8 },
  // The card's buttons and what they report, full width under the rest.
  actions: { ...asDiv, alignSelf: 'stretch', flexDirection: 'column', gap: 8, marginTop: 14 },
  // The card while it loads: grey in the place of its lines and its button, each as tall as
  // what comes, so the page does not move when it does.
  ghost: { alignSelf: 'stretch' },
  bar: { borderRadius: 4, backgroundColor: color.surface3 },
  ghostKicker: { width: '22%', height: 11, marginVertical: 3 },
  ghostTitle: { width: '58%', height: 18, marginTop: 9, marginBottom: 3 },
  ghostMeta: { width: '40%', height: 12, marginTop: 7, marginBottom: 2 },
  ghostButton: { height: 54, marginTop: 14, borderRadius: radius },
  hidden: { ...readerOnly },
});

// Whether a slot holds something to draw: what is not there, false or an empty line is not.
const shows = (node: ReactNode): boolean =>
  node !== undefined && node !== null && node !== false && node !== '';

// A version in a card: a newer one on offer (outlined in ink, as drawn) with what it
// replaces and its notes behind "What's new", or the one the speaker runs. Its buttons and
// what they report go under it.
export function VersionCard({
  offer,
  kicker,
  title,
  meta,
  notes,
  children,
}: {
  readonly offer?: boolean;
  readonly kicker: string;
  readonly title: string;
  readonly meta?: ReactNode;
  readonly notes?: string | undefined;
  readonly children?: ReactNode;
}): ReactElement {
  const { t } = useI18n();
  const [showNotes, setShowNotes] = useState(false);
  const notesId = useId();
  const { own, margin, onY } = usePageBox('card');
  return (
    <View
      role="region"
      {...placed(onY)}
      aria-label={title}
      style={[s.card, offer === true && s.offer, own && { marginTop: margin }]}
    >
      <PageBoxesContext.Provider value={null}>
        <Text {...paragraph} style={s.kicker}>
          {kicker}
        </Text>
        <Text {...paragraph} style={s.title}>
          {title}
        </Text>
        {shows(meta) && (
          <Text {...paragraph} style={s.meta}>
            {meta}
          </Text>
        )}
        {Boolean(notes) && (
          <TextButton
            expanded={showNotes}
            controls={notesId}
            onPress={() => setShowNotes((shown) => !shown)}
            style={s.more}
          >
            {t('whatsNew')}
          </TextButton>
        )}
        {notes && showNotes ? <ReleaseNotes id={notesId} md={notes} /> : null}
        {shows(children) && <View style={s.actions}>{children}</View>}
      </PageBoxesContext.Provider>
    </View>
  );
}

// A version card while the speaker's answer is on its way: the card's shapes in grey,
// breathing as the lists' skeletons, where it said "Not checked yet" over the version and
// swapped for a newer one a moment later. A fast answer never shows it.
export function VersionCardLoading(): ReactElement {
  const { t } = useI18n();
  const { own, margin, onY } = usePageBox('card');
  const late = useEnter({ opacity: 0 }, 'base', 'ease', 250);
  const breathe = useBreathe(1800);
  return (
    <Animated.View
      role="status"
      {...placed(onY)}
      style={[s.card, own && { marginTop: margin }, late]}
    >
      <Text style={s.hidden}>{t('loading')}</Text>
      <Animated.View aria-hidden style={[s.ghost, breathe]}>
        <View style={[s.bar, s.ghostKicker]} />
        <View style={[s.bar, s.ghostTitle]} />
        <View style={[s.bar, s.ghostMeta]} />
        <View style={[s.bar, s.ghostButton]} />
      </Animated.View>
    </Animated.View>
  );
}
