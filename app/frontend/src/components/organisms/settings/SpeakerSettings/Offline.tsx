// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../../../atoms/Button';
import { Icon, type IconName } from '../../../atoms/Icon';
import { ModelArt } from '../../../molecules/ModelArt';
import { useDrawingDisc } from '../../../molecules/ModelArt/disc';
import { Frame } from '../../../molecules/SaveBar';
import { SetMenu } from '../../../molecules/SetMenu';
import { useI18n } from '../../../../lib/i18n';
import { paragraph } from '../../../../ui/roles';
import {
  asDiv,
  asTextBlock,
  bleed,
  color,
  gutter,
  inheritFont,
  leading,
  weight,
} from '../../../../ui/tokens';

const DISC = 120;

const s = StyleSheet.create({
  head: {
    ...asDiv,
    alignItems: 'center',
    marginHorizontal: bleed,
    paddingTop: 24,
    paddingHorizontal: gutter,
    paddingBottom: 28,
    backgroundColor: color.surface,
  },
  disc: {
    ...asDiv,
    width: DISC,
    height: DISC,
    padding: 18,
    borderRadius: DISC / 2,
    backgroundColor: color.surface2,
  },
  // It is not there: its drawing stands back.
  drawing: { width: '100%', height: '100%', opacity: 0.45 },
  name: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 18,
    textAlign: 'center',
    fontSize: 20,
    lineHeight: leading(20, 1.3),
    ...weight(700),
    color: color.ink,
  },
  state: {
    ...asTextBlock,
    ...inheritFont,
    marginTop: 4,
    textAlign: 'center',
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink3,
  },
  tip: {
    ...asDiv,
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: 14,
    paddingVertical: 16,
    paddingHorizontal: gutter,
  },
  tipText: { ...asDiv, flexGrow: 1, flexShrink: 1, flexBasis: '0%', minWidth: 0 },
  tipTitle: { ...inheritFont, fontSize: 15, lineHeight: 22, ...weight(600), color: color.ink },
  tipBody: {
    ...inheritFont,
    marginTop: 2,
    fontSize: 13,
    lineHeight: leading(13, 1.5),
    color: color.ink3,
  },
});

function Tip({
  icon,
  title,
  text,
}: {
  readonly icon: IconName;
  readonly title: string;
  readonly text: string;
}): ReactElement {
  const Glyph = Icon[icon];
  return (
    <View style={s.tip}>
      <View aria-hidden>
        <Glyph
          width={22}
          height={22}
          strokeWidth={1.8}
          style={{ display: 'block', color: color.ink }}
        />
      </View>
      <View style={s.tipText}>
        <Text role="heading" aria-level={3} style={s.tipTitle}>
          {title}
        </Text>
        <Text {...paragraph} style={s.tipBody}>
          {text}
        </Text>
      </View>
    </View>
  );
}

// The speaker does not answer: which one it is, two things to try and one button that asks
// it again. The page fills by itself once the speaker is back.
export function OfflineSpeaker({
  name,
  model,
  onRetry,
}: {
  readonly name: string;
  readonly model?: string | undefined;
  readonly onRetry: () => Promise<void>;
}): ReactElement {
  const { t } = useI18n();
  const lift = useDrawingDisc();
  const [asking, setAsking] = useState(false);
  const retry = async () => {
    setAsking(true);
    await onRetry();
    setAsking(false);
  };
  return (
    <>
      <View style={s.head}>
        <View aria-hidden style={[s.disc, lift]}>
          <View style={s.drawing}>
            <ModelArt model={model} />
          </View>
        </View>
        <Text role="heading" aria-level={2} style={s.name}>
          {name}
        </Text>
        <Text {...paragraph} role="status" style={s.state}>
          {t('offline')}
        </Text>
      </View>
      <SetMenu title={t('offlineTry')}>
        <Tip icon="wifi" title={t('offlinePowerTitle')} text={t('offlinePower')} />
        <Tip icon="plug" title={t('offlinePlugTitle')} text={t('offlinePlug')} />
      </SetMenu>
      <Frame>
        <Button
          variant="stockholm"
          disabled={asking}
          busy={asking}
          onPress={() => {
            void retry();
          }}
        >
          {t('offlineRetry')}
        </Button>
      </Frame>
    </>
  );
}
