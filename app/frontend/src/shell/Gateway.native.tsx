// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useState, type ReactElement, type ReactNode } from 'react';
import { AppState, ScrollView, View } from 'react-native';
import { o } from '../components/organisms/OfflinePage/look';
import { addNetworkStateListener, getIpAddressAsync } from 'expo-network';
import { setTargetDevice } from '../lib/base';
import { setGateway } from '../lib/origin';
import { PREF, readPref, removePref, writePref } from '../lib/storage';
import { stockInfo } from '../lib/install/stock';
import { browse, browseStock, scanNetwork, type Access } from '../native/discovery';
import { Denied, Permission, Welcome } from '../native/FirstStart';
import { InstallWizard, type InstallTarget } from '../native/install';
import { SpeakerList, type Stock } from '../native/gatewayList';
import { GATEWAY_PREF, pinned } from '../native/gatewayPref';
import { AddressPage, answers, HomeSkeleton, stillThere } from './gatewayParts';

// The app's way in. The web page is served by a speaker and reaches every other one through
// it. Here the last gateway is just one candidate alongside the current network's speakers.
const WELCOMED_PREF = 'soundtap.welcomed';
// How long the search shows rows still being looked for.
const PATIENCE_MS = 6000;
const CHECK_MS = 15000;
const SCAN_AFTER_MS = 1500;

// A development build may skip the mDNS searches, so it never finds the owner's own
// speakers; the scan of the phone's own /24 still runs (on an emulator, its virtual network,
// where a fake Bose speaker answers).
const noMdns = process.env['EXPO_PUBLIC_SOUNDTAP_NO_MDNS'] === '1';

// Recheck on resume and while visible. A Wi-Fi to Wi-Fi move can leave the connection
// type unchanged, and a speaker can go back to Bose without a network change at all.
function useNetwork(active: string | null, restart: () => void): void {
  const lost = useEffectEvent(restart);
  useEffect(() => {
    if (pinned) return undefined;
    const watch = stillThere(active, lost, getIpAddressAsync);
    const check = () => {
      if (AppState.currentState === 'active') void watch.check().catch(() => undefined);
    };
    check();
    const timer = setInterval(check, CHECK_MS);
    const network = addNetworkStateListener(check);
    const state = AppState.addEventListener('change', check);
    return () => {
      watch.stop();
      clearInterval(timer);
      network.remove();
      state.remove();
    };
  }, [active]);
}

// A speaker joins the list once: by its address, or by its ID at another address.
function withStock(list: Stock[], item: Stock): Stock[] {
  const id = item.speaker?.deviceID ?? '';
  const known = list.some((x) => x.ip === item.ip || (id !== '' && x.speaker?.deviceID === id));
  return known ? list : [...list, item];
}

interface Tell {
  // A SoundTap speaker answered at this origin.
  accept: (origin: string) => void;
  slow: () => void;
  stale: (origin: string) => void;
  access: (value: Access) => void;
  stock: (update: (list: Stock[]) => Stock[]) => void;
}

// One round of the search: the kept gateway, mDNS and, a little later, the phone's /24.
// Returns its stop.
function search(tell: Tell): () => void {
  let done = false;
  const accept = (origin: string): void => {
    if (done) return;
    done = true;
    tell.accept(origin);
  };
  const kept = readPref(GATEWAY_PREF);
  if (kept) {
    void answers(kept).then((ok) => {
      if (ok) accept(kept);
      else if (!done) tell.stale(kept);
    });
  }
  const timer = setTimeout(() => {
    tell.slow();
    if (kept && readPref(GATEWAY_PREF) === kept) tell.stale(kept);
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
          if (!done) tell.access(value);
        },
      });
  const add = (item: Stock): void => {
    if (done || !item.speaker) return;
    tell.stock((list) => withStock(list, item));
  };
  const stopStock = noMdns
    ? () => undefined
    : browseStock({
        onFound: ({ service, ip }) => {
          void stockInfo(ip).then((speaker) => add({ service, ip, speaker }));
        },
        onLost: (service) => tell.stock((list) => list.filter((x) => x.service !== service)),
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
}

function useGateway(searching: boolean) {
  const [active, setActive] = useState<string | null>(pinned ?? null);
  const [round, setRound] = useState(0);
  const [slow, setSlow] = useState(false);
  const [stock, setStock] = useState<Stock[]>([]);
  const [access, setAccess] = useState<Access>('unknown');
  const [stale, setStale] = useState<string | null>(null);
  const restart = (): void => {
    setStock([]);
    setSlow(false);
    setStale(null);
    setAccess('unknown');
    setActive(null);
    setRound((n) => n + 1);
  };
  useNetwork(active, restart);
  // The search was denied the network. The owner may have allowed it since: in the settings, or
  // on iOS's own question, which counts as denied while it stays open for long.
  const resumed = useEffectEvent(restart);
  const denied = access === 'denied';
  useEffect(() => {
    if (!denied) return undefined;
    const state = AppState.addEventListener('change', (now) => {
      if (now === 'active') resumed();
    });
    return () => state.remove();
  }, [denied]);
  const forget = (): void => {
    removePref(GATEWAY_PREF);
    removePref(PREF.rooms);
    setTargetDevice('');
    setStale(null);
  };
  const connect = (origin: string): void => {
    if (origin !== readPref(GATEWAY_PREF)) forget();
    setGateway(origin);
    writePref(GATEWAY_PREF, origin);
    setActive(origin);
  };
  const found = useEffectEvent(connect);
  useEffect(() => {
    if (active || !searching || pinned) return undefined;
    return search({
      accept: (origin) => found(origin),
      slow: () => setSlow(true),
      stale: setStale,
      access: setAccess,
      stock: setStock,
    });
  }, [active, searching, round]);
  return { active, slow, stock, access, connect, stale, forget, restart, first: round === 0 };
}

// Draws the app once a gateway is known; until then the welcome (very first start), then the
// search.
type Intro = 'welcome' | 'permission' | null;

export function Gateway({ children }: { readonly children: ReactNode }): ReactElement {
  const [intro, setIntro] = useState<Intro>(() =>
    pinned || readPref(GATEWAY_PREF) || readPref(WELCOMED_PREF) ? null : 'welcome'
  );
  const [installing, setInstalling] = useState<InstallTarget | null>(null);
  const [typing, setTyping] = useState(false);
  const { active, slow, stock, access, connect, stale, forget, restart, first } = useGateway(
    intro === null && installing === null && !typing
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
  // Set up before: at start, the home page's skeleton while the speaker used last is asked. A
  // search started again (Search again, the speaker lost) shows itself.
  if (first && readPref(GATEWAY_PREF) && !stale && !slow) return <HomeSkeleton />;
  if (typing) return <AddressPage onBack={() => setTyping(false)} onFound={connect} />;
  if (access === 'denied') return <Denied onAddress={() => setTyping(true)} />;
  return (
    <ScrollView style={o.page} contentContainerStyle={{ flexGrow: 1 }}>
      <SpeakerList
        slow={slow}
        stale={stale}
        stock={stock}
        onForget={forget}
        onRestart={restart}
        onInstall={(item) => setInstalling({ ip: item.ip, speaker: item.speaker })}
        onUnseen={() => setInstalling('unseen')}
        onAddress={() => setTyping(true)}
      />
      {installing !== null && (
        <InstallWizard
          target={installing}
          onClose={() => setInstalling(null)}
          onDone={(origin) => {
            setInstalling(null);
            connect(origin);
          }}
        />
      )}
    </ScrollView>
  );
}
