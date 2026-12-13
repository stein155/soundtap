// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useState, type ReactElement, type ReactNode } from 'react';
import { AppState, ScrollView, StyleSheet, Text, TextInput, View } from 'react-native';
import { Button } from '../components/atoms/Button';
import { Spinner } from '../components/atoms/Spinner';
import { Icon } from '../components/atoms/Icon';
import { ModelArt } from '../components/molecules/ModelArt';
import { useDrawingDisc } from '../components/molecules/ModelArt/disc';
import { o } from '../components/organisms/OfflinePage/look';
import { useI18n } from '../lib/i18n';
import { addNetworkStateListener, getIpAddressAsync } from 'expo-network';
import { setTargetDevice } from '../lib/base';
import { setGateway } from '../lib/origin';
import { PREF, readPref, removePref, writePref } from '../lib/storage';
import { Tap } from '../ui/Tap';
import { color, inheritFont, radius, weight } from '../ui/tokens';
import { appT } from '../native/appMessages';
import { stockInfo, type StockSpeaker } from '../lib/install/stock';
import { browse, browseStock, scanNetwork, type Access } from '../native/discovery';
import { Denied, Permission, Welcome } from '../native/FirstStart';
import { InstallWizard, type InstallTarget } from '../native/install';

// The app's way in. The web page is served by a speaker and reaches every other one through
// it. Here the last gateway is just one candidate alongside the current network's speakers.
// EXPO_PUBLIC_SOUNDTAP_GATEWAY pins development builds to the demo server.
const GATEWAY_PREF = 'soundtap.gateway';
const WELCOMED_PREF = 'soundtap.welcomed';
const PROBE_MS = 4000;
// How long the search shows rows still being looked for.
const PATIENCE_MS = 6000;
const CHECK_MS = 15000;
const SCAN_AFTER_MS = 1500;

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
  form: { gap: 10, paddingHorizontal: 16, paddingTop: 8 },
  field: {
    ...inheritFont,
    minHeight: 50,
    paddingHorizontal: 14,
    borderRadius: radius,
    borderWidth: 1,
    borderColor: color.borderStrong,
    backgroundColor: color.surface,
    fontSize: 16,
    color: color.ink,
  },
  error: { ...inheritFont, fontSize: 13, color: color.danger, textAlign: 'center' },
});

// Whether a SoundTap speaker answers at origin.
async function answers(origin: string, ms = PROBE_MS): Promise<boolean> {
  const c = new AbortController();
  const timer = setTimeout(() => c.abort(), ms);
  try {
    const r = await fetch(`${origin}/api/version`, { signal: c.signal });
    if (!r.ok) return false;
    const version: unknown = await r.json();
    return (
      !!version &&
      typeof version === 'object' &&
      'api' in version &&
      typeof version.api === 'number'
    );
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}

// An address as typed: 192.168.1.20, 192.168.1.20:8080 or a full http:// URL.
function originOf(text: string): string | null {
  const t = text.trim().replace(/\/+$/u, '');
  if (/^https?:\/\/[^\s/]+$/u.test(t)) return t;
  const m = /^(?<host>[\w.-]+)(?::(?<port>\d{1,5}))?$/u.exec(t);
  if (!m?.groups) return null;
  const port = m.groups['port'];
  return `http://${m.groups['host'] ?? ''}${port ? `:${port}` : ''}`;
}

const pinned = process.env['EXPO_PUBLIC_SOUNDTAP_GATEWAY'];
// A development build may skip the mDNS searches, so it never finds the owner's own
// speakers; the scan of the phone's own /24 still runs (on an emulator, its virtual network,
// where a fake Bose speaker answers).
const noMdns = process.env['EXPO_PUBLIC_SOUNDTAP_NO_MDNS'] === '1';

// Recheck on resume and while visible. A Wi-Fi to Wi-Fi move can leave the connection
// type unchanged, and a speaker can go back to Bose without a network change at all.
function useNetwork(active: string | null, restart: () => void): void {
  useEffect(() => {
    if (pinned) return undefined;
    let stopped = false;
    let previous = '';
    let checking = false;
    const check = async () => {
      if (checking || AppState.currentState !== 'active') return;
      checking = true;
      const ip = await getIpAddressAsync().catch(() => '');
      if (stopped) return;
      const moved = previous && ip && previous !== ip;
      previous = ip || previous;
      if (moved || (active && !(await answers(active)))) {
        if (!stopped) restart();
      }
      checking = false;
    };
    void check();
    const timer = setInterval(() => void check(), CHECK_MS);
    const network = addNetworkStateListener(() => void check());
    const state = AppState.addEventListener('change', () => void check());
    return () => {
      stopped = true;
      clearInterval(timer);
      network.remove();
      state.remove();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- restart only updates state
  }, [active]);
}

// A speaker that still runs Bose's software, as the search found it.
interface Stock {
  service: string;
  ip: string;
  speaker: StockSpeaker | null;
}

function useGateway(searching: boolean) {
  const [active, setActive] = useState<string | null>(pinned ?? null);
  const [round, setRound] = useState(0);
  const [slow, setSlow] = useState(false);
  const [stock, setStock] = useState<Stock[]>([]);
  const [access, setAccess] = useState<Access>('unknown');
  const [stale, setStale] = useState<string | null>(null);
  const restart = () => {
    setStock([]);
    setSlow(false);
    setStale(null);
    setAccess('unknown');
    setActive(null);
    setRound((n) => n + 1);
  };
  useNetwork(active, restart);
  const forget = () => {
    removePref(GATEWAY_PREF);
    removePref(PREF.rooms);
    setTargetDevice('');
    setStale(null);
  };
  const connect = (origin: string) => {
    if (origin !== readPref(GATEWAY_PREF)) forget();
    setGateway(origin);
    writePref(GATEWAY_PREF, origin);
    setActive(origin);
  };
  useEffect(() => {
    if (active || !searching || pinned) return undefined;
    let done = false;
    const accept = (origin: string) => {
      if (done) return;
      done = true;
      connect(origin);
    };
    const kept = readPref(GATEWAY_PREF);
    if (kept) {
      void answers(kept).then((ok) => {
        if (ok) accept(kept);
        else if (!done) setStale(kept);
      });
    }
    const timer = setTimeout(() => {
      setSlow(true);
      if (kept && readPref(GATEWAY_PREF) === kept) setStale(kept);
    }, PATIENCE_MS);
    const stop = noMdns
      ? () => undefined
      : browse({
          onFound: (sp) => {
            const origin = sp.port === 80 ? `http://${sp.ip}` : `http://${sp.ip}:${sp.port}`;
            void answers(origin).then((ok) => {
              if (ok) accept(origin);
            });
          },
          onLost: () => undefined,
          onAccess: (value) => {
            if (!done) setAccess(value);
          },
        });
    const add = (item: Stock) => {
      if (done || !item.speaker) return;
      setStock((list) =>
        list.some(
          (x) =>
            x.ip === item.ip ||
            (item.speaker?.deviceID && x.speaker?.deviceID === item.speaker.deviceID)
        )
          ? list
          : [...list, item]
      );
    };
    const stopStock = noMdns
      ? () => undefined
      : browseStock({
          onFound: ({ service, ip }) => {
            void stockInfo(ip).then((speaker) => add({ service, ip, speaker }));
          },
          onLost: (service) => setStock((list) => list.filter((x) => x.service !== service)),
        });
    const scan = setTimeout(() => {
      void scanNetwork(
        (ip, speaker) => add({ service: `scan:${ip}`, ip, speaker }),
        async (origin, ms) => {
          if (await answers(origin, ms)) accept(origin);
        },
        () => done
      );
    }, SCAN_AFTER_MS);
    return () => {
      done = true;
      stop();
      stopStock();
      clearTimeout(timer);
      clearTimeout(scan);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- one search per network or retry
  }, [active, searching, round]);
  return { active, slow, stock, access, connect, stale, forget, restart };
}

function Bone({ width, height }: { width: number; height: number }): ReactElement {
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
      </View>
      <Tap label={`${at('install')} ${name}`} onPress={onInstall} style={s.install}>
        <Text style={s.installText}>{at('install')}</Text>
      </Tap>
    </View>
  );
}

function AddressForm({ onFound }: { readonly onFound: (origin: string) => void }): ReactElement {
  const { lang, t } = useI18n();
  const at = appT(lang);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const origin = originOf(text);
  const submit = async () => {
    if (!origin || busy) return;
    setBusy(true);
    setFailed(false);
    const ok = await answers(origin);
    setBusy(false);
    if (ok) onFound(origin);
    else setFailed(true);
  };
  return (
    <View style={s.form}>
      <TextInput
        value={text}
        onChangeText={(v) => {
          setText(v);
          setFailed(false);
        }}
        onSubmitEditing={() => void submit()}
        placeholder="192.168.1.20"
        placeholderTextColor={color.ink3}
        aria-label={t('ipAddress')}
        autoCapitalize="none"
        autoCorrect={false}
        keyboardType="decimal-pad"
        autoFocus
        returnKeyType="go"
        style={s.field}
      />
      {failed && <Text style={s.error}>{at('notASpeaker')}</Text>}
      <Tap onPress={() => void submit()} disabled={!origin || busy} style={o.primary}>
        <Text style={o.primaryText}>{at('connect')}</Text>
      </Tap>
    </View>
  );
}

// Draws the app once a gateway is known; until then the welcome (very first start), then the
// search: SoundTap speakers open at once, Bose ones are listed to install.
type Intro = 'welcome' | 'permission' | null;

export function Gateway({ children }: { readonly children: ReactNode }): ReactElement {
  const { lang, t } = useI18n();
  const at = appT(lang);
  const [intro, setIntro] = useState<Intro>(() =>
    pinned || readPref(GATEWAY_PREF) || readPref(WELCOMED_PREF) ? null : 'welcome'
  );
  const [installing, setInstalling] = useState<InstallTarget | null>(null);
  const [typing, setTyping] = useState(false);
  const { active, slow, stock, access, connect, stale, forget, restart } = useGateway(
    intro === null && !installing && !typing
  );
  if (active) {
    if (pinned) setGateway(pinned);
    return <View style={{ flex: 1 }}>{children}</View>;
  }
  if (intro === 'welcome') return <Welcome onNext={() => setIntro('permission')} />;
  if (intro === 'permission') {
    return (
      <Permission
        onNext={() => {
          writePref(WELCOMED_PREF, '1');
          setIntro(null);
        }}
      />
    );
  }
  if (typing) {
    return (
      <ScrollView
        style={o.page}
        contentContainerStyle={o.pageIn}
        keyboardShouldPersistTaps="handled"
      >
        <View style={[o.bar, { justifyContent: 'flex-start' }]}>
          <Tap label={at('back')} onPress={() => setTyping(false)} style={o.x}>
            <Icon.back width={22} height={22} />
          </Tap>
        </View>
        <View style={[o.head, { alignItems: 'flex-start' }]}>
          <Text role="heading" aria-level={1} style={[o.title, { textAlign: 'left' }]}>
            {at('addressTitle')}
          </Text>
          <Text style={[o.text, { textAlign: 'left', maxWidth: undefined }]}>
            {at('addressText')}
          </Text>
        </View>
        <AddressForm onFound={connect} />
      </ScrollView>
    );
  }
  if (access === 'denied') return <Denied onAddress={() => setTyping(true)} />;
  const wizard = installing !== null && (
    <InstallWizard
      target={installing}
      onClose={() => setInstalling(null)}
      onDone={(origin) => {
        setInstalling(null);
        connect(origin);
      }}
    />
  );
  return (
    <ScrollView style={o.page} contentContainerStyle={{ flexGrow: 1 }}>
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
      {stale && (
        <View style={s.row}>
          <View style={s.rowText}>
            <Text style={s.rowName}>{stale}</Text>
            <Text style={s.rowSub}>{t('offline')}</Text>
          </View>
          <Button variant="ghost" onPress={forget}>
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
        <StockRow
          key={item.ip}
          item={item}
          line={i > 0}
          onInstall={() => setInstalling({ ip: item.ip, speaker: item.speaker })}
        />
      ))}
      {!slow && <Pending line={stock.length > 0} />}
      {!slow && stock.length === 0 && <Pending line />}
      {!slow && stock.length === 0 && <Pending line />}
      <Text style={s.note}>
        {stock.length > 0 ? at('boseOnlyNote') : at(slow ? 'noSpeakersFound' : 'opensAtOnce')}
      </Text>
      <View style={[o.actions, { marginTop: 'auto', paddingHorizontal: 16, paddingBottom: 28 }]}>
        {slow && (
          <Button variant="ghost" style={o.other} onPress={restart}>
            {t('wifiSearchAgain')}
          </Button>
        )}
        <Button variant="ghost" style={o.other} onPress={() => setInstalling('unseen')}>
          {at('notListed')}
        </Button>
        <Button variant="ghost" style={o.other} onPress={() => setTyping(true)}>
          {at('addByAddress')}
        </Button>
      </View>
      {wizard}
    </ScrollView>
  );
}
