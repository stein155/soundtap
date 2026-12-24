// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { Linking, StyleSheet, Text, View } from 'react-native';
import { ModelArt } from '../../components/molecules/ModelArt';
import { useDrawingDisc } from '../../components/molecules/ModelArt/disc';
import { o } from '../../components/organisms/OfflinePage/look';
import type { StockSpeaker } from '../../lib/install/stock';
import { color, inheritFont, leading, weight } from '../../ui/tokens';
import type { InstallKey, InstallT } from './messages';
import { Consent } from './parts';
import { named } from './screens';

// Where going back to Bose is told (docs/owners/install.md, on the documentation site).
const BACK_TO_BOSE = 'https://stein155.github.io/soundtap/owners/install/#going-back-to-bose';

const s = StyleSheet.create({
  section: {
    ...inheritFont,
    ...weight(700),
    paddingVertical: 13,
    paddingHorizontal: 16,
    fontSize: 13,
    letterSpacing: 0.5,
    color: color.ink2,
    backgroundColor: color.surface3,
  },
  list: { paddingVertical: 4, paddingHorizontal: 16, backgroundColor: color.surface },
  item: {
    ...inheritFont,
    paddingVertical: 8,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink2,
  },
  link: { ...weight(600), color: color.ink, textDecorationLine: 'underline' },
});

// What changes on the speaker, and the owner's yes to it.
export function Confirm({
  speaker,
  note,
  t,
  agreed,
  onAgree,
}: {
  readonly speaker: StockSpeaker | null;
  // What the owner should know first about a model SoundTap has not run on yet.
  readonly note: InstallKey | null;
  readonly t: InstallT;
  readonly agreed: boolean;
  readonly onAgree: (v: boolean) => void;
}): ReactElement {
  const lift = useDrawingDisc();
  return (
    <>
      <View style={o.head}>
        <View aria-hidden style={[o.disc, lift]}>
          <View style={{ width: '100%', height: '100%' }}>
            <ModelArt model={speaker?.type} />
          </View>
        </View>
        <Text style={o.name}>{named(speaker, t)}</Text>
        <Text role="heading" aria-level={1} style={o.title}>
          {t('confirmTitle')}
        </Text>
        <Text style={o.text}>{t('confirmText')}</Text>
      </View>
      <Text role="heading" aria-level={2} style={s.section}>
        {t('confirmChanges')}
      </Text>
      <View style={s.list}>
        {note !== null && <Text style={s.item}>{`• ${t(note)}`}</Text>}
        <Text style={s.item}>{`• ${t('confirmOverwrite')}`}</Text>
        <Text style={s.item}>{`• ${t('confirmControl')}`}</Text>
        <Text style={s.item}>
          {`• ${t('confirmBack')} `}
          <Text
            role="link"
            style={s.link}
            onPress={() => {
              void Linking.openURL(BACK_TO_BOSE);
            }}
          >
            {t('confirmBackLink')}
          </Text>
        </Text>
      </View>
      <View style={{ paddingHorizontal: 16, paddingTop: 16 }}>
        <Consent checked={agreed} label={t('confirmCheck')} onChange={onAgree} />
      </View>
    </>
  );
}
