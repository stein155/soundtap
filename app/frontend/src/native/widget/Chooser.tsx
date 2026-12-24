// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useState, type ReactElement } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import type { WidgetConfigurationScreenProps } from 'react-native-android-widget';
import { Button } from '../../components/atoms/Button';
import { SheetLoading } from '../../components/molecules/SheetLoading';
import { ModelArt } from '../../components/molecules/ModelArt';
import { row } from '../../components/molecules/SetItem/styles';
import { SetMenu } from '../../components/molecules/SetMenu';
import { Icon } from '../../components/atoms/Icon';
import { Tap } from '../../ui/Tap';
import { useLanguage } from '../../hooks/useLanguage';
import { getDevices } from '../../lib/api';
import { I18nContext, useI18n } from '../../lib/i18n';
import { byName } from '../../lib/rooms';
import type { SpeakerDevice } from '../../lib/types';
import { useBoot } from '../../shell/boot';
import { SafeArea } from '../../shell/SafeArea';
import { SystemBars } from '../../shell/SystemBars';
import { color, gutter, inheritFont, insetBottom, insetTop, weight } from '../../ui/tokens';
import { appT } from '../appMessages';
import { chooseSpeaker, chosenSpeaker } from './store';
import { ready, redraw, refresh } from './update';
import { usualSpeaker } from './view';

// The page Android opens when a widget is placed, and later from a long press on it: which
// speaker it is for.
const s = StyleSheet.create({
  page: { flex: 1, backgroundColor: color.bg },
  head: { paddingTop: insetTop, backgroundColor: color.surface },
  title: {
    ...inheritFont,
    ...weight(700),
    paddingHorizontal: 16,
    lineHeight: 56,
    fontSize: 15,
    letterSpacing: 0.5,
    textAlign: 'center',
    color: color.ink,
  },
  // The rows reach the edges through this margin, as on every page of the app.
  content: { flexGrow: 1, paddingHorizontal: gutter, paddingBottom: insetBottom + 24 },
  row: { minHeight: 68, paddingVertical: 8 },
  marked: { boxShadow: `inset 3px 0 0 ${color.ink}` },
  art: { width: 44, height: 44 },
  text: { flex: 1 },
  name: { ...weight(500) },
  chosen: { ...weight(700) },
  model: { ...inheritFont, fontSize: 12, color: color.ink3 },
  note: { ...inheritFont, paddingVertical: 16, fontSize: 14, lineHeight: 21, color: color.ink3 },
});

type Found = SpeakerDevice[] | 'asking' | 'none' | 'offline';

async function findSpeakers(): Promise<Found> {
  const { found } = await ready();
  if (!found) return 'none';
  return getDevices().then(
    (devices) => devices.sort(byName),
    () => 'offline' as const
  );
}

function Speaker({
  speaker,
  on,
  onPress,
}: {
  readonly speaker: SpeakerDevice;
  readonly on: boolean;
  readonly onPress: () => void;
}): ReactElement {
  return (
    <Tap
      role="radio"
      checked={on}
      onPress={onPress}
      style={[row.row, s.row, on && s.marked]}
      hoveredStyle={row.hovered}
    >
      <View aria-hidden style={[row.art, s.art]}>
        <View style={row.drawing}>
          <ModelArt model={speaker.model} />
        </View>
      </View>
      <View style={s.text}>
        <Text numberOfLines={1} style={[row.label, s.name, on && s.chosen]}>
          {speaker.name}
        </Text>
        <Text style={s.model}>{speaker.model.replace(/^SoundTouch (?=Wireless)/u, '')}</Text>
      </View>
      {on && <Icon.check width={20} height={20} strokeWidth={2.2} style={{ color: color.ink }} />}
    </Tap>
  );
}

function Speakers({ widgetInfo, setResult }: WidgetConfigurationScreenProps): ReactElement {
  const { t, lang } = useI18n();
  const [found, setFound] = useState<Found>('asking');
  const [chosen, setChosen] = useState('');
  const look = useEffectEvent(() => {
    void findSpeakers().then(setFound);
    void chosenSpeaker(widgetInfo.widgetId).then(setChosen);
  });
  useEffect(() => look(), []);
  const choose = async (id: string): Promise<void> => {
    setChosen(id);
    await chooseSpeaker(widgetInfo.widgetId, id);
    await redraw(id);
    setResult('ok');
    await refresh(id);
  };
  if (found === 'asking') return <SheetLoading />;
  if (typeof found === 'string') {
    return (
      <>
        <Text style={s.note}>
          {found === 'none' ? appT(lang)('widgetNoSpeaker') : t('offlineTitle')}
        </Text>
        {found === 'offline' && (
          <Button
            onPress={() => {
              setFound('asking');
              void findSpeakers().then(setFound);
            }}
          >
            {t('offlineRetry')}
          </Button>
        )}
      </>
    );
  }
  return (
    <View role="radiogroup" aria-label={appT(lang)('widgetSpeaker')}>
      <SetMenu title={appT(lang)('widgetSpeaker')}>
        {found.map((d) => (
          <Speaker
            key={d.id}
            speaker={d}
            on={d.id === (chosen === '' ? usualSpeaker(found) : chosen)}
            onPress={() => {
              void choose(d.id);
            }}
          />
        ))}
      </SetMenu>
    </View>
  );
}

function Page(props: WidgetConfigurationScreenProps): ReactElement {
  const i18n = useLanguage();
  return (
    <I18nContext.Provider value={i18n}>
      <SystemBars />
      <View style={s.head}>
        <Text role="heading" aria-level={1} style={s.title}>
          {appT(i18n.lang)('widget')}
        </Text>
      </View>
      <ScrollView style={s.page} contentContainerStyle={s.content}>
        <Speakers {...props} />
      </ScrollView>
    </I18nContext.Provider>
  );
}

export default function Chooser(props: WidgetConfigurationScreenProps): ReactElement {
  const booted = useBoot();
  return (
    <SafeArea>
      <View style={s.page}>{booted && <Page {...props} />}</View>
    </SafeArea>
  );
}
