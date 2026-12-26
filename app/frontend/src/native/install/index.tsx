// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import {
  Animated,
  Linking,
  Platform,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { Button } from '../../components/atoms/Button';
import { Icon } from '../../components/atoms/Icon';
import { o } from '../../components/organisms/OfflinePage/look';
import { useEscape } from '../../hooks/useEscape';
import { useI18n } from '../../lib/i18n';
import { addressKeys } from '../../ui/addressKeys';
import { usePush } from '../../ui/motion';
import { Tap } from '../../ui/Tap';
import { color, inheritFont, weight } from '../../ui/tokens';
import { Window } from '../../ui/Window';
import { ports, stockInfo, webBase, type StockSpeaker } from '../../lib/install/stock';
import { packageOnce, type Phase } from './flow';
import { installT, type InstallT } from './messages';
import { firstSpeaker, screenOf, stoppable, type InstallTarget } from './phase';
import { StayAwake } from './StayAwake';
import { useGatewayHold } from '../gatewayPref';
import { Confirm } from './Confirm';
import { Heading, PhaseView } from './screens';
import { useSubject } from './Untested';
import { useInstall, usePrepare } from './useInstall';

export type { InstallTarget } from './phase';

// A development build may point the wizard at a fake speaker (EXPO_PUBLIC_SOUNDTAP_*_PORT).
const { env } = process;
ports.stock = Number(env['EXPO_PUBLIC_SOUNDTAP_STOCK_PORT'] ?? ports.stock);
ports.upload = Number(env['EXPO_PUBLIC_SOUNDTAP_UPLOAD_PORT'] ?? ports.upload);
ports.web = Number(env['EXPO_PUBLIC_SOUNDTAP_WEB_PORT'] ?? ports.web);

const s = StyleSheet.create({
  field: {
    ...inheritFont,
    minHeight: 50,
    paddingHorizontal: 14,
    borderRadius: 7,
    borderWidth: 1,
    borderColor: color.borderStrong,
    backgroundColor: color.surface,
    fontSize: 16,
    color: color.ink,
  },
  // The bar: the wizard's title in the middle, Close at the end while it may be left.
  barTitle: {
    ...inheritFont,
    ...weight(700),
    position: 'absolute',
    left: 56,
    right: 56,
    bottom: 0,
    height: 56,
    lineHeight: 56,
    fontSize: 15,
    textAlign: 'center',
    color: color.ink,
  },
  other: { width: '100%' },
});

function openWifi(): void {
  if (Platform.OS === 'android') void Linking.sendIntent('android.settings.WIFI_SETTINGS');
  else void Linking.openSettings();
}

// The address the owner types when the search found nothing, and what Bose's software
// at it tells.
function useAddress(target: InstallTarget | undefined) {
  const [ip, setIp] = useState(typeof target === 'object' ? target.ip : '');
  const [speaker, setSpeaker] = useState(firstSpeaker(target));
  const [looking, setLooking] = useState(false);
  const ready = /^\d{1,3}(?:\.\d{1,3}){3}$/u.test(ip.trim());
  const next = async (): Promise<void> => {
    if (!ready || looking) return;
    setLooking(true);
    setSpeaker(await stockInfo(ip.trim()));
    setLooking(false);
  };
  return { ip, setIp, speaker, setSpeaker, looking, ready, next };
}

function AddressField({
  ip,
  onChange,
  onNext,
  t,
}: {
  readonly ip: string;
  readonly onChange: (ip: string) => void;
  readonly onNext: () => void;
  readonly t: InstallT;
}): ReactElement {
  return (
    <>
      <Heading eyebrow={t('title')} title={t('askAddress')} text={t('askAddressText')} />
      <View style={{ paddingHorizontal: 16, paddingTop: 12 }}>
        <TextInput
          value={ip}
          onChangeText={onChange}
          onSubmitEditing={onNext}
          returnKeyType="next"
          placeholder="192.168.1.20"
          placeholderTextColor={color.ink3}
          aria-label={t('address')}
          {...addressKeys}
          style={s.field}
        />
      </View>
    </>
  );
}

// What an install under way, or ended, offers.
function PhaseActions({
  phase,
  t,
  onRetry,
  onClose,
  onDone,
}: {
  readonly phase: Phase | null;
  readonly t: InstallT;
  readonly onRetry: () => void;
  readonly onClose: () => void;
  readonly onDone: (origin: string) => void;
}): ReactElement | null {
  if (phase === null) return null;
  if (phase.kind === 'ap' || phase.kind === 'join') {
    return (
      <Tap onPress={openWifi} style={o.primary}>
        <Text style={o.primaryText}>{t('apOpenWifi')}</Text>
      </Tap>
    );
  }
  if (phase.kind === 'done') {
    return (
      <>
        <Tap onPress={() => onDone(webBase(phase.ip))} style={o.primary}>
          <Text style={o.primaryText}>{t('openSpeaker')}</Text>
        </Tap>
        <Button variant="ghost" style={s.other} onPress={onClose}>
          {t('another')}
        </Button>
      </>
    );
  }
  if (phase.kind === 'failed') {
    return (
      <Tap onPress={onRetry} style={o.primary}>
        <Text style={o.primaryText}>{t('retry')}</Text>
      </Tap>
    );
  }
  // Under way and still to be stopped (the design's "Voorbereiden"): Cancel under it.
  if (!stoppable(phase)) return null;
  return (
    <Button variant="ghost" style={s.other} onPress={onClose}>
      {t('cancel')}
    </Button>
  );
}

// The wizard's title, and Close while it may be left.
function Bar({
  t,
  onClose,
}: {
  readonly t: InstallT;
  readonly onClose: (() => void) | null;
}): ReactElement {
  return (
    <View style={o.bar}>
      <Text role="heading" aria-level={2} style={s.barTitle}>
        {t('title')}
      </Text>
      {onClose !== null && (
        <Tap label={t('cancel')} onPress={onClose} style={o.x}>
          <Icon.close width={22} height={22} />
        </Tap>
      )}
    </View>
  );
}

function ConfirmActions({
  agreed,
  t,
  onStart,
  onBack,
}: {
  readonly agreed: boolean;
  readonly t: InstallT;
  readonly onStart: () => void;
  readonly onBack: () => void;
}): ReactElement {
  return (
    <>
      <Tap onPress={onStart} disabled={!agreed} style={[o.primary, !agreed && { opacity: 0.4 }]}>
        <Text style={o.primaryText}>{t('start')}</Text>
      </Tap>
      <Button variant="ghost" style={s.other} onPress={onBack}>
        {t('back')}
      </Button>
    </>
  );
}

// The app's install wizard (design: "Installeren"): asks the owner to agree that SoundTap
// replaces Bose's software, then shows one figure for the whole install. Leaving it stops
// what it waits for; what the speaker already does goes on.
export function InstallWizard({
  target,
  onClose,
  onDone,
}: {
  readonly target?: InstallTarget;
  readonly onClose: () => void;
  // Where SoundTap answers, and which speaker that is as Bose's software told it.
  readonly onDone: (origin: string, speaker: StockSpeaker | null) => void;
}): ReactElement {
  const { lang } = useI18n();
  const t = installT(lang);
  useGatewayHold();
  const unseen = target === 'unseen';
  const a = useAddress(target);
  const [stuOf] = useState(packageOnce);
  const before = usePrepare(unseen, t, stuOf);
  const [agreed, setAgreed] = useState(false);
  const { phase: installing, run } = useInstall(t, stuOf);
  const phase = installing ?? before.phase;
  const { speaker, note, go, ask, sheet } = useSubject(a.speaker ?? null, before.speaker, t, (on) =>
    run(unseen ? null : a.ip.trim(), on)
  );
  const next = (): void => {
    void a.next();
  };
  const back = (): void => {
    if (target !== undefined) {
      onClose();
      return;
    }
    a.setSpeaker(undefined);
    setAgreed(false);
  };
  const asking = phase === null && a.speaker === undefined;
  const confirming = phase === null && a.speaker !== undefined;
  const screen = screenOf(phase, asking, confirming);
  const pushIn = usePush(screen);
  // Not while SoundTap goes onto the speaker, as the cross is gone then too.
  useEscape(true, () => {
    if (confirming) back();
    else if (stoppable(phase)) onClose();
  });
  return (
    <Window visible animationType="slide" onRequestClose={onClose}>
      {screen === 'run' && <StayAwake />}
      <ScrollView
        style={o.page}
        contentContainerStyle={o.pageIn}
        keyboardShouldPersistTaps="handled"
      >
        <Bar t={t} onClose={stoppable(phase) ? onClose : null} />
        <Animated.View style={pushIn}>
          {asking && <AddressField ip={a.ip} onChange={a.setIp} onNext={next} t={t} />}
          {confirming && (
            <Confirm speaker={speaker} note={note} t={t} agreed={agreed} onAgree={setAgreed} />
          )}
          {phase !== null && <PhaseView phase={phase} speaker={speaker} unseen={unseen} t={t} />}
        </Animated.View>
        <View style={o.actions}>
          {asking && (
            <Tap onPress={next} disabled={!a.ready || a.looking} busy={a.looking} style={o.primary}>
              <Text style={o.primaryText}>{t('next')}</Text>
            </Tap>
          )}
          {confirming && <ConfirmActions agreed={agreed} t={t} onStart={ask} onBack={back} />}
          <PhaseActions
            phase={phase}
            t={t}
            onRetry={installing === null ? before.run : go}
            onClose={onClose}
            onDone={(origin) => onDone(origin, a.speaker ?? before.speaker)}
          />
        </View>
      </ScrollView>
      {sheet}
    </Window>
  );
}
