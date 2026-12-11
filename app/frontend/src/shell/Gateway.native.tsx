// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import { ScrollView, StyleSheet, Text, TextInput, View } from 'react-native';
import { Button } from '../components/atoms/Button';
import { Spinner } from '../components/atoms/Spinner';
import { Icon } from '../components/atoms/Icon';
import { ModelArt } from '../components/molecules/ModelArt';
import { useDrawingDisc } from '../components/molecules/ModelArt/disc';
import { o } from '../components/organisms/OfflinePage/look';
import { useI18n } from '../lib/i18n';
import { setGateway } from '../lib/origin';
import { readPref, writePref } from '../lib/storage';
import { Tap } from '../ui/Tap';
import { color, inheritFont, radius, shadow, weight } from '../ui/tokens';
import { appT } from '../native/appMessages';
import { stockInfo, type StockSpeaker } from '../lib/install/stock';
import { browse, browseStock, scanStock, type Access } from '../native/discovery';
import { Denied, Permission, Welcome } from '../native/FirstStart';
import { InstallWizard, type InstallTarget } from '../native/install';

// The app's way in. The web page is served by a speaker and reaches every other one through
// it; the app picks such a speaker first, its gateway. The last one used is kept, and the app
// opens on it at once, as the web page opens on its speaker (an offline gateway shows the
// home page's own offline page). Only the first time, or with none answering, it searches:
// mDNS, for SoundTap speakers and for ones that still run Bose's software, which can get
// SoundTap from here; else an address typed here. The very first start explains SoundTap and
// the local-network permission first. EXPO_PUBLIC_SOUNDTAP_GATEWAY pins a development build
// to one (the demo server), and then nothing else is looked for.
const GATEWAY_PREF = 'soundtap.gateway';
const WELCOMED_PREF = 'soundtap.welcomed';
const PROBE_MS = 4000;
// How long the search shows rows still being looked for.
const PATIENCE_MS = 6000;
// A kept gateway that has not answered yet: after QUIET_MS the home page dims under a
// "searching" pill; after GONE_MS the search starts. Most starts answer before either.
const QUIET_MS = 3000;
const GONE_MS = 8000;
const RETRY_MS = 1500;
// How long mDNS may take to announce a Bose speaker before the network is scanned.
const SCAN_AFTER_MS = 3000;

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
  dim: { flex: 1, opacity: 0.45 },
  pillAt: { position: 'absolute', top: 120, left: 0, right: 0, alignItems: 'center' },
  pill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingVertical: 12,
    paddingHorizontal: 20,
    borderRadius: 999,
    backgroundColor: color.surface,
    ...shadow,
  },
  pillText: { ...inheritFont, ...weight(600), fontSize: 15, color: color.ink },
});

// Whether a SoundTap speaker answers at origin.
async function answers(origin: string): Promise<boolean> {
  const c = new AbortController();
  const timer = setTimeout(() => c.abort(), PROBE_MS);
  try {
    const r = await fetch(`${origin}/api/version`, { signal: c.signal });
    return r.ok;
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

// The gateway to open on before any search: the pinned one, else the last one used.
function cached(): string | null {
  const known = pinned ?? readPref(GATEWAY_PREF);
  if (known) setGateway(known);
  return known ?? null;
}

type Quiet = 'no' | 'quiet';

// A kept gateway is opened at once; meanwhile it is asked whether it answers. Quiet for a
// while: the caller dims the page under a pill; quiet for long: the search starts.
function useKept(kept: string | null, onGone: () => void): Quiet {
  const [quiet, setQuiet] = useState<Quiet>('no');
  useEffect(() => {
    if (!kept || pinned) return undefined;
    let over = false;
    let answered = false;
    const ask = async () => {
      while (!over && !answered) {
        if (await answers(kept)) {
          answered = true;
          if (!over) setQuiet('no');
          return;
        }
        await new Promise((r) => setTimeout(r, RETRY_MS));
      }
    };
    const dim = setTimeout(() => {
      if (!answered) setQuiet('quiet');
    }, QUIET_MS);
    const gone = setTimeout(() => {
      if (answered) return;
      over = true;
      onGone();
    }, GONE_MS);
    void ask();
    return () => {
      over = true;
      clearTimeout(dim);
      clearTimeout(gone);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once per kept gateway
  }, [kept]);
  return quiet;
}

// A speaker that still runs Bose's software, as the search found it.
interface Stock {
  service: string;
  ip: string;
  speaker: StockSpeaker | null;
}

function useGateway(searching: boolean): {
  found: boolean;
  slow: boolean;
  quiet: Quiet;
  stock: Stock[];
  access: Access;
  use: (origin: string) => void;
} {
  const [kept, setKept] = useState(cached);
  const [found, setFound] = useState(() => kept !== null);
  const [slow, setSlow] = useState(false);
  const [stock, setStock] = useState<Stock[]>([]);
  const [access, setAccess] = useState<Access>('unknown');
  const quiet = useKept(kept, () => {
    setKept(null);
    setFound(false);
  });
  const use = (origin: string) => {
    setGateway(origin);
    writePref(GATEWAY_PREF, origin);
    setFound(true);
  };
  useEffect(() => {
    if (found || !searching || pinned) return undefined;
    const timer = setTimeout(() => setSlow(true), PATIENCE_MS);
    let done = false;
    const stop = noMdns
      ? () => undefined
      : browse({
          onFound: (sp) => {
            const origin = sp.port === 80 ? `http://${sp.ip}` : `http://${sp.ip}:${sp.port}`;
            void answers(origin).then((ok) => {
              if (ok && !done) {
                done = true;
                use(origin);
              }
            });
          },
          onLost: () => undefined,
          onAccess: setAccess,
        });
    let seen = 0;
    const add = (item: Stock) => {
      if (done) return;
      seen += 1;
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
    // Not every network passes mDNS on: with no Bose speaker announced soon, ask around.
    const scan = setTimeout(() => {
      if (seen === 0) {
        void scanStock(
          (ip, speaker) => add({ service: `scan:${ip}`, ip, speaker }),
          () => done
        );
      }
    }, SCAN_AFTER_MS);
    return () => {
      done = true;
      stop();
      stopStock();
      clearTimeout(timer);
      clearTimeout(scan);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- one search, while none is known
  }, [found, searching]);
  return { found, slow, quiet: found ? quiet : 'no', stock, access, use };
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
  const { lang } = useI18n();
  const at = appT(lang);
  const [intro, setIntro] = useState<Intro>(() =>
    pinned || cached() !== null || readPref(WELCOMED_PREF) ? null : 'welcome'
  );
  const { found, slow, quiet, stock, access, use } = useGateway(intro === null);
  const [installing, setInstalling] = useState<InstallTarget | null>(null);
  const [typing, setTyping] = useState(false);
  if (found) {
    // One tree either way: the page keeps its state when the pill comes and goes.
    const dimmed = quiet === 'quiet';
    return (
      <View style={{ flex: 1 }}>
        <View
          style={[{ flex: 1 }, dimmed && s.dim]}
          pointerEvents={dimmed ? 'none' : 'auto'}
          aria-hidden={dimmed}
        >
          {children}
        </View>
        {dimmed && (
          <View style={s.pillAt} pointerEvents="none">
            <View role="status" style={s.pill}>
              <Spinner small />
              <Text style={s.pillText}>{at('findingSpeakers')}…</Text>
            </View>
          </View>
        )}
      </View>
    );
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
        <AddressForm onFound={use} />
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
        use(origin);
      }}
    />
  );
  return (
    <ScrollView style={o.page} contentContainerStyle={{ flexGrow: 1 }}>
      <View style={s.top}>
        <Text role="heading" aria-level={1} style={s.title}>
          {at('yourSpeakers')}
        </Text>
        <View role="status" style={s.searching}>
          <Spinner small />
          <Text style={s.sub}>{at('searching')}</Text>
        </View>
      </View>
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
      <Pending line={stock.length > 0} />
      {stock.length === 0 && <Pending line />}
      {stock.length === 0 && <Pending line />}
      <Text style={s.note}>
        {stock.length > 0 ? at('boseOnlyNote') : at(slow ? 'noSpeakersFound' : 'opensAtOnce')}
      </Text>
      <View style={[o.actions, { marginTop: 'auto', paddingHorizontal: 16, paddingBottom: 28 }]}>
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
