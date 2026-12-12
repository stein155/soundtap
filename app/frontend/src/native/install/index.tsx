// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement } from 'react';
import {
  Linking,
  Modal,
  Platform,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { Button } from '../../components/atoms/Button';
import { Icon } from '../../components/atoms/Icon';
import { ModelArt } from '../../components/molecules/ModelArt';
import { useDrawingDisc } from '../../components/molecules/ModelArt/disc';
import { modelKey } from '../../components/molecules/ModelArt/model';
import { ProgressRing } from '../../components/molecules/ProgressRing';
import { o } from '../../components/organisms/OfflinePage/look';
import { useI18n } from '../../lib/i18n';
import { Spinner } from '../../components/atoms/Spinner';
import { Tap } from '../../ui/Tap';
import { color, inheritFont, leading, weight } from '../../ui/tokens';
import {
  ports,
  stockInfo,
  webBase,
  type StockSpeaker,
  type UpdateState,
} from '../../lib/install/stock';
import { findUploadPage, install, type Phase } from './flow';
import { installT, type InstallKey, type InstallT } from './messages';
import { Consent, Installed, SetupMode } from './parts';

// A development build may point the wizard at a fake speaker (EXPO_PUBLIC_SOUNDTAP_*_PORT).
const env = process.env;
ports.stock = Number(env['EXPO_PUBLIC_SOUNDTAP_STOCK_PORT'] ?? ports.stock);
ports.upload = Number(env['EXPO_PUBLIC_SOUNDTAP_UPLOAD_PORT'] ?? ports.upload);
ports.web = Number(env['EXPO_PUBLIC_SOUNDTAP_WEB_PORT'] ?? ports.web);

// Where going back to Bose is told (docs/owners/install.md, on the documentation site).
const BACK_TO_BOSE = 'https://stein155.github.io/soundtap/owners/install/#going-back-to-bose';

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
  run: {
    flexGrow: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 32,
    paddingVertical: 24,
  },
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
  done: { alignItems: 'center', paddingTop: 28, paddingHorizontal: 24, paddingBottom: 28 },
  steps: {
    paddingTop: 12,
    paddingBottom: 8,
    paddingHorizontal: 16,
    backgroundColor: color.surface,
  },
  step: { flexDirection: 'row', gap: 6, paddingVertical: 6 },
  stepNo: {
    ...inheritFont,
    minWidth: 14,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink,
  },
  stepText: {
    ...inheritFont,
    flexShrink: 1,
    fontSize: 14,
    lineHeight: leading(14, 1.5),
    color: color.ink,
  },
  waiting: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 12,
    paddingHorizontal: 16,
    borderTopWidth: 1,
    borderTopColor: color.border,
    backgroundColor: color.surface,
  },
  waitingText: { ...inheritFont, flexShrink: 1, fontSize: 13, color: color.ink3 },
  other: { width: '100%' },
});

// The one figure the owner sees: how far the whole install is, and what it does now in
// plain words. Over the network that is the speaker's own figure; through setup mode the
// app's download is the first 40 % and the upload the rest.
function progress(phase: Phase): { percent: number; status: InstallKey } {
  const byState: Record<UpdateState, InstallKey> = {
    idle: 'preparing',
    checking: 'preparing',
    downloading: 'downloading',
    authenticating: 'installing',
    installing: 'installing',
    completed: 'restarting',
  };
  switch (phase.kind) {
    case 'http':
      return { percent: phase.percent, status: byState[phase.state] };
    case 'fetch':
      return { percent: phase.percent * 0.4, status: 'downloading' };
    case 'send':
      return { percent: 40 + phase.percent * 0.6, status: 'installing' };
    case 'restart':
    case 'done':
      return { percent: 100, status: 'restarting' };
    default:
      return { percent: 0, status: 'preparing' };
  }
}

// Whether the install may still be left without a trace: nothing is written to the speaker
// before it downloads SoundTap itself or the app sends it.
function stoppable(phase: Phase | null): boolean {
  if (phase === null) return true;
  switch (phase.kind) {
    case 'reach':
    case 'fetch':
    case 'ap':
    case 'join':
    case 'done':
    case 'failed':
      return true;
    case 'http':
      return phase.state === 'idle' || phase.state === 'checking';
    default:
      return false;
  }
}

// The network a speaker opens once SoundTap is on it without Wi-Fi: SoundTap, its model and
// the end of its MAC, as soundtapd names it (identityDefaults). Null when the search did not
// tell the MAC.
function setupNetwork(speaker: StockSpeaker | null): string | null {
  const mac = speaker?.deviceID.toUpperCase() ?? '';
  if (!/^[0-9A-F]{12}$/u.test(mac)) return null;
  return `SoundTap ${modelKey(speaker?.type).toUpperCase()} ${mac.slice(-6)}`;
}

function openWifi(): void {
  if (Platform.OS === 'android') void Linking.sendIntent('android.settings.WIFI_SETTINGS');
  else void Linking.openSettings();
}

function Heading({ eyebrow, title, text }: { eyebrow: string; title: string; text: string }) {
  return (
    <View style={[o.head, { alignItems: 'flex-start' }]}>
      <Text style={[o.name, { textAlign: 'left' }]}>{eyebrow}</Text>
      <Text role="heading" aria-level={1} style={[o.title, { textAlign: 'left' }]}>
        {title}
      </Text>
      <Text style={[o.text, { textAlign: 'left', maxWidth: undefined }]}>{text}</Text>
    </View>
  );
}

// The speaker's name and model, as Bose's software gave them, for the eyebrow.
function named(speaker: StockSpeaker | null, t: InstallT): string {
  if (!speaker) return t('thisSpeaker');
  return speaker.type ? `${speaker.name} · ${speaker.type}` : speaker.name;
}

function Confirm({
  speaker,
  t,
  agreed,
  onAgree,
}: {
  readonly speaker: StockSpeaker | null;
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
        <Text style={s.item}>• {t('confirmOverwrite')}</Text>
        <Text style={s.item}>• {t('confirmControl')}</Text>
        <Text style={s.item}>
          • {t('confirmBack')}{' '}
          <Text role="link" style={s.link} onPress={() => void Linking.openURL(BACK_TO_BOSE)}>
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

function Running({
  phase,
  speaker,
  t,
}: {
  readonly phase: Phase;
  readonly speaker: StockSpeaker | null;
  readonly t: InstallT;
}): ReactElement {
  const { percent, status } = progress(phase);
  return (
    <View style={s.run}>
      <ProgressRing
        model={speaker?.type}
        percent={percent}
        eyebrow={named(speaker, t)}
        status={t(status)}
        label={t('title')}
      >
        {t('runText')}
      </ProgressRing>
    </View>
  );
}

// The end (design: "Klaar"): the speaker ticked on its disc, its name, and that it is back
// in a minute.
function Done({
  speaker,
  t,
}: {
  readonly speaker: StockSpeaker | null;
  readonly t: InstallT;
}): ReactElement {
  return (
    <View style={[s.done, { backgroundColor: color.surface }]}>
      <Installed model={speaker?.type} />
      <Text style={o.name}>{speaker?.name ?? t('thisSpeaker')}</Text>
      <Text role="heading" aria-level={1} style={o.title}>
        {t('doneTitle')}
      </Text>
      <Text style={o.text}>{t('doneText')}</Text>
    </View>
  );
}

// What to do, a numbered line each, and what the wizard waits for meanwhile.
function Steps({ lines, waiting }: { lines: string[]; waiting: string }): ReactElement {
  return (
    <>
      <View role="list" style={s.steps}>
        {lines.map((line, i) => (
          <View key={line} role="listitem" style={s.step}>
            <Text style={s.stepNo}>{i + 1}.</Text>
            <Text style={s.stepText}>{line}</Text>
          </View>
        ))}
      </View>
      <View role="status" style={s.waiting}>
        <Spinner small />
        <Text style={s.waitingText}>{waiting}</Text>
      </View>
    </>
  );
}

function PhaseView({
  phase,
  speaker,
  unseen,
  t,
}: {
  readonly phase: Phase;
  readonly speaker: StockSpeaker | null;
  readonly unseen: boolean;
  readonly t: InstallT;
}): ReactElement {
  const name = speaker?.name ?? t('thisSpeaker');
  switch (phase.kind) {
    case 'join': {
      const network = setupNetwork(speaker);
      return (
        <>
          <Heading
            eyebrow={t('joinEyebrow', { name })}
            title={t('joinTitle')}
            text={t('joinText')}
          />
          <Steps
            lines={[t('join1'), network ? t('joinNetwork', { network }) : t('join2'), t('join3')]}
            waiting={t('joinWaiting')}
          />
        </>
      );
    }
    case 'ap': {
      const display = modelKey(speaker?.type) === 'st20';
      return (
        <>
          <Heading
            eyebrow={unseen ? t('apNewEyebrow') : t('apEyebrow', { name })}
            title={t('apTitle')}
            text={t(unseen ? 'apNewText' : 'apText')}
          />
          <SetupMode
            model={speaker?.type}
            labels={{
              preset: t('apKeyPreset'),
              volume: t('apKeyVolume'),
              light: t('apSeeLight'),
              display: t('apSeeDisplay'),
            }}
          />
          <Steps
            lines={[t('apHoldFor'), t(display ? 'apDisplay' : 'apLight'), t('apJoin')]}
            waiting={t('apWaiting')}
          />
        </>
      );
    }
    case 'done':
      return <Done speaker={speaker} t={t} />;
    case 'failed':
      return <Heading eyebrow={named(speaker, t)} title={t('failedTitle')} text={phase.why} />;
    default:
      return <Running phase={phase} speaker={speaker} t={t} />;
  }
}

function useInstall(t: InstallT) {
  const [phase, setPhase] = useState<Phase | null>(null);
  const stop = useRef(false);
  useEffect(
    () => () => {
      stop.current = true;
    },
    []
  );
  const run = (ip: string | null) => {
    stop.current = false;
    setPhase({ kind: 'reach' });
    void install(ip, { phase: setPhase, log: () => undefined, cancelled: () => stop.current }, t);
  };
  return { phase, run };
}

// Which speaker the wizard is for: one the search found (its address, and what Bose's
// software told about it), or one it did not find, which the owner puts in setup mode.
// Without one the wizard asks for an address.
export type InstallTarget = { ip: string; speaker: StockSpeaker | null } | 'unseen';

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
  readonly onDone: (origin: string) => void;
}): ReactElement {
  const { lang } = useI18n();
  const t = installT(lang);
  const unseen = target === 'unseen';
  const [ip, setIp] = useState(typeof target === 'object' ? target.ip : '');
  // undefined: not asked yet; null: Bose's software did not answer (setup mode may still).
  const [speaker, setSpeaker] = useState<StockSpeaker | null | undefined>(
    target === undefined ? undefined : unseen ? null : target.speaker
  );
  const go = () => run(unseen ? null : ip.trim());
  // A speaker the search did not find: first the way to setup mode, and only once it answers
  // there the question whether SoundTap may replace Bose's software.
  const [inSetup, setInSetup] = useState(!unseen);
  useEffect(() => {
    if (!unseen) return undefined;
    let left = false;
    void findUploadPage('', { cancelled: () => left }).then((host) => {
      if (host !== null && !left) setInSetup(true);
    });
    return () => {
      left = true;
    };
  }, [unseen]);
  const [looking, setLooking] = useState(false);
  const [agreed, setAgreed] = useState(false);
  const { phase, run } = useInstall(t);
  const ready = /^\d{1,3}(\.\d{1,3}){3}$/u.test(ip.trim());
  const next = async () => {
    if (!ready || looking) return;
    setLooking(true);
    setSpeaker(await stockInfo(ip.trim()));
    setLooking(false);
  };
  const asking = phase === null && speaker === undefined;
  const confirming = phase === null && speaker !== undefined && inSetup;
  const waiting = phase === null && !inSetup;
  // Under way and still to be stopped (the design's "Voorbereiden"): Cancel under it.
  const running =
    phase !== null && stoppable(phase) && !['ap', 'join', 'done', 'failed'].includes(phase.kind);
  return (
    <Modal
      visible
      statusBarTranslucent
      navigationBarTranslucent
      animationType="slide"
      onRequestClose={onClose}
    >
      <ScrollView
        style={o.page}
        contentContainerStyle={o.pageIn}
        keyboardShouldPersistTaps="handled"
      >
        <View style={o.bar}>
          <Text role="heading" aria-level={2} style={s.barTitle}>
            {t('title')}
          </Text>
          {stoppable(phase) && (
            <Tap label={t('cancel')} onPress={onClose} style={o.x}>
              <Icon.close width={22} height={22} />
            </Tap>
          )}
        </View>
        {asking && (
          <>
            <Heading eyebrow={t('title')} title={t('askAddress')} text={t('askAddressText')} />
            <View style={{ paddingHorizontal: 16, paddingTop: 12 }}>
              <TextInput
                value={ip}
                onChangeText={setIp}
                onSubmitEditing={() => void next()}
                returnKeyType="next"
                placeholder="192.168.1.20"
                placeholderTextColor={color.ink3}
                aria-label={t('address')}
                keyboardType="decimal-pad"
                style={s.field}
              />
            </View>
          </>
        )}
        {confirming && (
          <Confirm speaker={speaker ?? null} t={t} agreed={agreed} onAgree={setAgreed} />
        )}
        {waiting && <PhaseView phase={{ kind: 'ap' }} speaker={null} unseen t={t} />}
        {phase !== null && (
          <PhaseView phase={phase} speaker={speaker ?? null} unseen={unseen} t={t} />
        )}
        <View style={o.actions}>
          {asking && (
            <Tap
              onPress={() => void next()}
              disabled={!ready || looking}
              busy={looking}
              style={o.primary}
            >
              <Text style={o.primaryText}>{t('next')}</Text>
            </Tap>
          )}
          {confirming && (
            <>
              <Tap onPress={go} disabled={!agreed} style={[o.primary, !agreed && { opacity: 0.4 }]}>
                <Text style={o.primaryText}>{t('start')}</Text>
              </Tap>
              <Button
                variant="ghost"
                style={s.other}
                onPress={() => {
                  if (target !== undefined) {
                    onClose();
                    return;
                  }
                  setSpeaker(undefined);
                  setAgreed(false);
                }}
              >
                {t('back')}
              </Button>
            </>
          )}
          {(waiting || phase?.kind === 'ap' || phase?.kind === 'join') && (
            <Tap onPress={openWifi} style={o.primary}>
              <Text style={o.primaryText}>{t('apOpenWifi')}</Text>
            </Tap>
          )}
          {phase?.kind === 'done' && (
            <>
              <Tap onPress={() => onDone(webBase(phase.ip))} style={o.primary}>
                <Text style={o.primaryText}>{t('openSpeaker')}</Text>
              </Tap>
              <Button variant="ghost" style={s.other} onPress={onClose}>
                {t('another')}
              </Button>
            </>
          )}
          {running && (
            <Button variant="ghost" style={s.other} onPress={onClose}>
              {t('cancel')}
            </Button>
          )}
          {phase?.kind === 'failed' && (
            <Tap onPress={go} style={o.primary}>
              <Text style={o.primaryText}>{t('retry')}</Text>
            </Tap>
          )}
        </View>
      </ScrollView>
    </Modal>
  );
}
