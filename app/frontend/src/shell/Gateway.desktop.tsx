// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { invoke } from '@tauri-apps/api/core';
import { useEffect, useEffectEvent, useState, type ReactElement, type ReactNode } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import { Button } from '../components/atoms/Button';
import { Spinner } from '../components/atoms/Spinner';
import { o } from '../components/organisms/OfflinePage/look';
import { useI18n } from '../lib/i18n';
import { setGateway } from '../lib/origin';
import { PREF, readPref, removePref, writePref } from '../lib/storage';
import { appT } from '../native/appMessages';
import { appFrame, color, inheritFont, weight } from '../ui/tokens';
import { SetupPage } from '../pages/SetupPage';
import { AddressPage, answers, HomeSkeleton, onSetupNetwork, stillThere } from './gatewayParts';
import { TitleStrip } from './TitleStrip';

// The desktop app's way in, as the phone app's (Gateway.native.tsx): the speaker it used
// last, else the first SoundTap speaker the network search finds (discovery.rs in
// app/desktop), else an address typed in. VITE_SOUNDTAP_GATEWAY pins a development build
// to the demo server. Installing SoundTap on a Bose speaker is the phone app's for now.
// As there, a speaker that stops answering, or a move to another network, starts the search
// again.
const GATEWAY_PREF = 'soundtap.gateway';
// How long one network search listens.
const SEARCH_MS = 5000;
// How often the speaker in use is asked whether it is still there.
const CHECK_MS = 15000;

const env: Partial<Record<string, string>> = import.meta.env;
const pinned = env['VITE_SOUNDTAP_GATEWAY'] ?? '';
if (pinned) setGateway(pinned);

const s = StyleSheet.create({
  // As tall as the window, as the app's own frame is: the page has no height to fill.
  frame: { ...appFrame, flexDirection: 'column' },
  top: { paddingTop: 24, paddingBottom: 20, paddingHorizontal: 24, backgroundColor: color.surface },
  title: {
    ...inheritFont,
    ...weight(600),
    fontSize: 26,
    letterSpacing: 26 * -0.018,
    color: color.ink,
  },
  searching: { flexDirection: 'row', alignItems: 'center', gap: 8, marginTop: 6 },
  sub: { ...inheritFont, fontSize: 13, color: color.ink3 },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingVertical: 12,
    paddingHorizontal: 24,
    backgroundColor: color.surface,
  },
  rowText: { flex: 1 },
  rowName: { ...inheritFont, ...weight(600), fontSize: 15, color: color.ink },
  note: {
    ...inheritFont,
    marginTop: 16,
    marginHorizontal: 24,
    fontSize: 13,
    lineHeight: 19,
    color: color.ink3,
  },
});

interface Found {
  ip: string;
  port: number;
}

const originOf = ({ ip, port }: Found): string =>
  port === 80 ? `http://${ip}` : `http://${ip}:${port}`;

// The first speaker that answers, of those the network search found.
async function search(): Promise<string | null> {
  const found = await invoke<Found[]>('find_speakers', { forMs: SEARCH_MS }).catch(
    (): Found[] => []
  );
  const origins = found.map(originOf);
  const ok = await Promise.all(origins.map(async (origin) => answers(origin)));
  return origins.find((_, i) => ok[i] === true) ?? null;
}

// Asks the speaker in use now and then, when the window comes back and when the network
// changes, whether it is still there; if not, restart searches again.
function useStillThere(active: string | null, restart: () => void): void {
  const lost = useEffectEvent(restart);
  useEffect(() => {
    if (pinned || !active) return undefined;
    const watch = stillThere(active, lost);
    const check = () => {
      if (document.visibilityState === 'visible') void watch.check().catch(() => undefined);
    };
    const timer = setInterval(check, CHECK_MS);
    window.addEventListener('online', check);
    document.addEventListener('visibilitychange', check);
    return () => {
      watch.stop();
      clearInterval(timer);
      window.removeEventListener('online', check);
      document.removeEventListener('visibilitychange', check);
    };
  }, [active]);
}

function useGateway(searching: boolean) {
  const [active, setActive] = useState<string | null>(pinned || null);
  const [round, setRound] = useState(0);
  const [failed, setFailed] = useState(false);
  const [stale, setStale] = useState<string | null>(null);
  const restart = () => {
    setFailed(false);
    setStale(null);
    setActive(null);
    setRound((n) => n + 1);
  };
  useStillThere(active, restart);
  const forget = () => {
    removePref(GATEWAY_PREF);
    removePref(PREF.rooms);
    setStale(null);
  };
  // As on the phone, a speaker's setup network is not kept: the speaker used last and its
  // rooms stay for when the computer is back on its own network.
  const connect = (origin: string) => {
    if (!onSetupNetwork(origin)) {
      if (origin !== readPref(GATEWAY_PREF)) forget();
      writePref(GATEWAY_PREF, origin);
    }
    setGateway(origin);
    setActive(origin);
  };
  const found = useEffectEvent(connect);
  useEffect(() => {
    if (active || !searching) return undefined;
    let stopped = false;
    const find = async () => {
      const kept = readPref(GATEWAY_PREF);
      const there = kept !== null && kept !== '' && (await answers(kept));
      if (kept && !there && !stopped) setStale(kept);
      const origin = there ? kept : await search();
      if (stopped) return;
      if (origin) found(origin);
      else setFailed(true);
    };
    find().catch(() => setFailed(true));
    return () => {
      stopped = true;
    };
  }, [active, searching, round]);
  // Nothing found: a laptop often starts before its Wi-Fi does, and the page then stayed on
  // "Search again" with the speaker back within seconds. While the window shows, the speaker
  // used last is asked again now and then and when the window comes back, and a network that
  // comes back searches again. Once a speaker is in use this stops: useStillThere watches it.
  const again = useEffectEvent(restart);
  useEffect(() => {
    if (active || !failed || !searching) return undefined;
    let stopped = false;
    const ask = () => {
      const kept = readPref(GATEWAY_PREF);
      if (!kept || document.visibilityState !== 'visible') return;
      void answers(kept).then((ok) => {
        if (ok && !stopped) found(kept);
      });
    };
    const online = () => again();
    const timer = setInterval(ask, CHECK_MS);
    window.addEventListener('online', online);
    document.addEventListener('visibilitychange', ask);
    return () => {
      stopped = true;
      clearInterval(timer);
      window.removeEventListener('online', online);
      document.removeEventListener('visibilitychange', ask);
    };
  }, [active, failed, searching]);
  return { active, failed, stale, connect, forget, again: restart, first: round === 0 };
}

// Draws the app once a speaker is known; until then the search, and the address to type.
export function Gateway({ children }: { readonly children: ReactNode }): ReactElement {
  const { lang, t } = useI18n();
  const at = appT(lang);
  const [typing, setTyping] = useState(false);
  const { active, failed, stale, connect, forget, again, first } = useGateway(!typing);
  if (active) {
    // There the app opens on choosing the speaker's Wi-Fi, as the speaker's own page does.
    if (onSetupNetwork(active)) return <SetupPage />;
    return <View style={{ flex: 1 }}>{children}</View>;
  }
  // Set up before: at start, the home page's skeleton while the speaker used last is looked
  // for, also at another address (an IP change), until the search finds nothing. A search
  // started again (Search again, the speaker lost) shows itself.
  if (first && readPref(GATEWAY_PREF) && !failed) return <HomeSkeleton />;
  if (typing) {
    return (
      <View style={s.frame}>
        <TitleStrip />
        <AddressPage
          onBack={() => {
            // The search starts again, and says so: one that failed before leaves no
            // "Search again" over it.
            setTyping(false);
            again();
          }}
          onFound={connect}
        />
      </View>
    );
  }
  return (
    <View style={[s.frame, { backgroundColor: color.bg }]}>
      <TitleStrip />
      <ScrollView style={o.page} contentContainerStyle={{ flexGrow: 1 }}>
        <View style={s.top}>
          <Text role="heading" aria-level={1} style={s.title}>
            {at('yourSpeakers')}
          </Text>
          {!failed && (
            <View role="status" style={s.searching}>
              <Spinner small />
              <Text style={s.sub}>{at('searching')}</Text>
            </View>
          )}
        </View>
        {Boolean(stale) && (
          <View style={s.row}>
            <View style={s.rowText}>
              <Text style={s.rowName}>{stale}</Text>
              <Text style={s.sub}>{t('offline')}</Text>
            </View>
            <Button variant="ghost" onPress={forget}>
              {t('wifiForget')}
            </Button>
          </View>
        )}
        <Text style={s.note}>{at(failed ? 'sameWifi' : 'opensAtOnce')}</Text>
        <View style={[o.actions, { marginTop: 'auto', paddingHorizontal: 24, paddingBottom: 28 }]}>
          {failed && (
            <Button variant="ghost" style={o.other} onPress={again}>
              {t('wifiSearchAgain')}
            </Button>
          )}
          <Button variant="ghost" style={o.other} onPress={() => setTyping(true)}>
            {at('addByAddress')}
          </Button>
        </View>
      </ScrollView>
    </View>
  );
}
