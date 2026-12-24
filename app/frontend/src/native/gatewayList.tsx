// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { ReactElement } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '../components/atoms/Button';
import { Spinner } from '../components/atoms/Spinner';
import { ModelArt } from '../components/molecules/ModelArt';
import { useDrawingDisc } from '../components/molecules/ModelArt/disc';
import { o } from '../components/organisms/OfflinePage/look';
import { useI18n } from '../lib/i18n';
import type { StockSpeaker } from '../lib/install/stock';
import { appT } from './appMessages';
import { installT } from './install/messages';
import { Tap } from '../ui/Tap';
import { color, inheritFont, radius, weight } from '../ui/tokens';

// The search's page in the app: SoundTap speakers open at once, Bose ones are listed to
// install.

const s = StyleSheet.create({
  top: { paddingTop: 64, paddingBottom: 20, paddingHorizontal: 16, backgroundColor: color.surface },
  title: {
    ...inheritFont,
    ...weight(600),
    fontSize: 26,
    letterSpacing: 26 * -0.018,
    color: color.ink,
  },
  searching: { flexDirection: 'row', alignItems: 'center', gap: 8, marginTop: 6 },
  sub: { ...inheritFont, fontSize: 13, color: color.ink3 },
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
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 64,
    paddingVertical: 10,
    paddingHorizontal: 16,
    backgroundColor: color.surface,
  },
  rowLine: { borderTopWidth: 1, borderTopColor: color.border },
  thumb: {
    width: 44,
    height: 44,
    padding: 6,
    borderRadius: 22,
    backgroundColor: color.surface2,
  },
  rowText: { flex: 1, minWidth: 0 },
  rowName: { ...inheritFont, ...weight(600), fontSize: 15, color: color.ink },
  rowSub: { ...inheritFont, fontSize: 12, color: color.ink3 },
  install: {
    minHeight: 36,
    paddingHorizontal: 14,
    borderRadius: radius,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: color.ink,
  },
  installText: {
    ...inheritFont,
    ...weight(700),
    fontSize: 11,
    letterSpacing: 0.2,
    textTransform: 'uppercase',
    color: color.bg,
  },
  bone: { backgroundColor: color.surface2, borderRadius: 4 },
  note: {
    ...inheritFont,
    marginTop: 12,
    marginHorizontal: 16,
    fontSize: 12,
    lineHeight: 18,
    color: color.ink3,
  },
});

// A speaker that still runs Bose's software, as the search found it.
export interface Stock {
  service: string;
  ip: string;
  speaker: StockSpeaker | null;
}

function Bone({
  width,
  height,
}: {
  readonly width: number;
  readonly height: number;
}): ReactElement {
  return <View style={[s.bone, { width, height }]} />;
}

// A row still being looked for.
function Pending({ line }: { readonly line: boolean }): ReactElement {
  return (
    <View aria-hidden style={[s.row, line && s.rowLine]}>
      <View style={[s.bone, { width: 44, height: 44, borderRadius: 22 }]} />
      <View style={{ gap: 8 }}>
        <Bone width={120} height={12} />
        <Bone width={180} height={10} />
      </View>
    </View>
  );
}

function StockRow({
  item,
  line,
  onInstall,
}: {
  readonly item: Stock;
  readonly line: boolean;
  readonly onInstall: () => void;
}): ReactElement {
  const { lang } = useI18n();
  const at = appT(lang);
  const name = item.speaker?.name ?? item.ip;
  const lift = useDrawingDisc();
  return (
    <View style={[s.row, line && s.rowLine]}>
      <View aria-hidden style={[s.thumb, lift]}>
        <ModelArt model={item.speaker?.type} />
      </View>
      <View style={s.rowText}>
        <Text style={s.rowName} numberOfLines={1}>
          {name}
        </Text>
        {item.speaker?.type ? <Text style={s.rowSub}>{item.speaker.type}</Text> : null}
        {item.speaker?.untested === true && (
          <Text style={s.rowSub}>{installT(lang)('untestedNote')}</Text>
        )}
      </View>
      <Tap label={`${at('install')} ${name}`} onPress={onInstall} style={s.install}>
        <Text style={s.installText}>{at('install')}</Text>
      </Tap>
    </View>
  );
}

export function SpeakerList({
  slow,
  stale,
  stock,
  onForget,
  onRestart,
  onInstall,
  onUnseen,
  onAddress,
}: {
  readonly slow: boolean;
  readonly stale: string | null;
  readonly stock: readonly Stock[];
  readonly onForget: () => void;
  readonly onRestart: () => void;
  readonly onInstall: (item: Stock) => void;
  readonly onUnseen: () => void;
  readonly onAddress: () => void;
}): ReactElement {
  const { lang, t } = useI18n();
  const at = appT(lang);
  return (
    <>
      <View style={s.top}>
        <Text role="heading" aria-level={1} style={s.title}>
          {at('yourSpeakers')}
        </Text>
        {!slow && (
          <View role="status" style={s.searching}>
            <Spinner small />
            <Text style={s.sub}>{at('searching')}</Text>
          </View>
        )}
      </View>
      {stale !== null && (
        <View style={s.row}>
          <View style={s.rowText}>
            <Text style={s.rowName}>{stale}</Text>
            <Text style={s.rowSub}>{t('offline')}</Text>
          </View>
          <Button variant="ghost" onPress={onForget}>
            {t('wifiForget')}
          </Button>
        </View>
      )}
      {stock.length > 0 && (
        <Text role="heading" aria-level={2} style={s.section}>
          {at('withBose')}
        </Text>
      )}
      {stock.map((item, i) => (
        <StockRow key={item.ip} item={item} line={i > 0} onInstall={() => onInstall(item)} />
      ))}
      {!slow && <Pending line={stock.length > 0} />}
      {!slow && stock.length === 0 && <Pending line />}
      {!slow && stock.length === 0 && <Pending line />}
      <Text style={s.note}>
        {stock.length > 0 ? at('boseOnlyNote') : at(slow ? 'noSpeakersFound' : 'opensAtOnce')}
      </Text>
      <View style={[o.actions, { marginTop: 'auto', paddingHorizontal: 16, paddingBottom: 28 }]}>
        {slow && (
          <Button variant="ghost" style={o.other} onPress={onRestart}>
            {t('wifiSearchAgain')}
          </Button>
        )}
        <Button variant="ghost" style={o.other} onPress={onUnseen}>
          {at('notListed')}
        </Button>
        <Button variant="ghost" style={o.other} onPress={onAddress}>
          {at('addByAddress')}
        </Button>
      </View>
    </>
  );
}
