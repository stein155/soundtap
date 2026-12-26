// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useState, type ReactElement } from 'react';
import { ScrollView, StyleSheet, Text, TextInput, View } from 'react-native';
import { Icon } from '../components/atoms/Icon';
import { SideNav } from '../components/organisms/DrawerMenu/SideNav';
import { HomeContent } from '../components/organisms/HomeContent';
import { o } from '../components/organisms/OfflinePage/look';
import { TopBar } from '../components/organisms/TopBar';
import { AppShell } from '../components/templates/AppShell';
import { useI18n } from '../lib/i18n';
import { SOUNDTAP_AP } from '../lib/install/stock';
import { appT } from '../native/appMessages';
import { Tap } from '../ui/Tap';
import { addressKeys } from '../ui/addressKeys';
import { color, inheritFont, radius } from '../ui/tokens';
import { useNav } from '../ui/useNav';

// What the phone app's and the desktop app's ways in share (Gateway.native.tsx,
// Gateway.desktop.tsx): whether a speaker answers, the home page's skeleton to start on, and
// the page to type its address on.
const s = StyleSheet.create({
  form: { gap: 10, paddingHorizontal: 16, paddingTop: 8 },
  error: { ...inheritFont, fontSize: 13, color: color.danger, textAlign: 'center' },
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
});

// How long a speaker has to answer.
const PROBE_MS = 4000;

// A speaker on its own setup network: it has no Wi-Fi yet (a factory reset and the phone's
// install wizard end there). Its address there is not where the app finds it next time.
export const onSetupNetwork = (origin: string): boolean => new URL(origin).hostname === SOUNDTAP_AP;

// Whether a SoundTap speaker answers at origin.
export async function answers(origin: string, ms = PROBE_MS): Promise<boolean> {
  const c = new AbortController();
  const timer = setTimeout(() => c.abort(), ms);
  try {
    const r = await fetch(`${origin}/api/version`, { signal: c.signal });
    if (!r.ok) return false;
    const version: unknown = await r.json();
    return (
      typeof version === 'object' &&
      version !== null &&
      'api' in version &&
      typeof version.api === 'number'
    );
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}

// Whether the speaker in use is still there, asked now and then by both ways in. The search
// starts again (restart) when the speaker stops answering, or when the device's own address
// changed since the last reading: a move to another network. An empty address (no network
// just now) is no reading. One question at a time; none restarts after stop.
export function stillThere(
  active: string | null,
  restart: () => void,
  address: () => Promise<string> = async () => Promise.resolve('')
): { check: () => Promise<void>; stop: () => void } {
  let stopped = false;
  let checking = false;
  let previous = '';
  const lost = async () => {
    const ip = await address().catch(() => '');
    const moved = previous !== '' && ip !== '' && ip !== previous;
    if (ip !== '') previous = ip;
    if (stopped) return false;
    return moved || (active !== null && !(await answers(active)));
  };
  return {
    check: async () => {
      if (checking) return Promise.resolve();
      checking = true;
      return lost()
        .then((gone) => {
          if (gone && !stopped) restart();
        })
        .finally(() => {
          checking = false;
        });
    },
    stop: () => {
      stopped = true;
    },
  };
}

const nothing = () => undefined;
const nowhere = {
  onRecent: nothing,
  onSpotify: nothing,
  onTuneIn: nothing,
  onPodcasts: nothing,
  onMediaServers: nothing,
  onAddSpeaker: nothing,
  onSettings: nothing,
};

// The home page's first frame, before its speaker has said anything: its menu, its bar and
// its start page with the history still loading (HomePage). A set-up app starts on it while
// the speaker it used last is looked for, also at another address, so the search no longer
// flashes by; the search shows once no speaker answers in time. Its buttons go nowhere for
// those few seconds.
export function HomeSkeleton(): ReactElement {
  const mode = useNav();
  return (
    <AppShell
      nav={mode === 'drawer' ? null : <SideNav mode={mode} {...nowhere} />}
      header={<TopBar onMenu={nothing} onPresets={nothing} />}
    >
      <HomeContent
        recent={[]}
        recentLoading
        speaker=""
        speakerName=""
        spotifyReady={null}
        onPlayRecent={nothing}
        onRemoveRecent={nothing}
        onAllRecent={nothing}
        onSearch={nothing}
      />
    </AppShell>
  );
}

// An address as typed: 192.168.1.20, 192.168.1.20:8080 or a full http:// URL.
function originOf(text: string): string | null {
  const t = text.trim().replace(/\/+$/u, '');
  if (/^https?:\/\/[^\s/]+$/u.test(t)) return t;
  const m = /^(?<host>[\w.-]+)(?::(?<port>\d{1,5}))?$/u.exec(t);
  if (!m?.groups) return null;
  const { host = '', port } = m.groups;
  return `http://${host}${port ? `:${port}` : ''}`;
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
  const submitNow = () => {
    submit().catch(() => undefined);
  };
  return (
    <View style={s.form}>
      <TextInput
        value={text}
        onChangeText={(v) => {
          setText(v);
          setFailed(false);
        }}
        onSubmitEditing={submitNow}
        placeholder="192.168.1.20"
        placeholderTextColor={color.ink3}
        aria-label={t('ipAddress')}
        autoCapitalize="none"
        autoCorrect={false}
        {...addressKeys}
        // eslint-disable-next-line jsx-a11y/no-autofocus -- the page is there to type the address: the field is all it holds
        autoFocus
        enterKeyHint="go"
        style={s.field}
      />
      {failed && <Text style={s.error}>{at('notASpeaker')}</Text>}
      <Tap onPress={submitNow} disabled={!origin || busy} style={o.primary}>
        <Text style={o.primaryText}>{at('connect')}</Text>
      </Tap>
    </View>
  );
}

// Where the owner types a speaker's address: the search found none, or not the one.
export function AddressPage({
  onBack,
  onFound,
}: {
  readonly onBack: () => void;
  readonly onFound: (origin: string) => void;
}): ReactElement {
  const { lang } = useI18n();
  const at = appT(lang);
  return (
    <ScrollView style={o.page} contentContainerStyle={o.pageIn} keyboardShouldPersistTaps="handled">
      <View style={[o.bar, { justifyContent: 'flex-start' }]}>
        <Tap label={at('back')} onPress={onBack} style={o.x}>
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
      <AddressForm onFound={onFound} />
    </ScrollView>
  );
}
