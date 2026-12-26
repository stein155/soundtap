// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { useEffect, useEffectEvent, useState, type ReactElement, type ReactNode } from 'react';
import { AppState, ScrollView, View } from 'react-native';
import { o } from '../components/organisms/OfflinePage/look';
import { addNetworkStateListener, getIpAddressAsync } from 'expo-network';
import { setGateway } from '../lib/origin';
import { PREF, readPref, removePref, writePref } from '../lib/storage';
import { installable, SOUNDTAP_AP, stockInfo } from '../lib/install/stock';
import { expectTrial } from '../hooks/trials';
import { browse, browseStock, scanNetwork, type Access } from '../native/discovery';
import { Denied, Permission, Welcome } from '../native/FirstStart';
import { InstallWizard, type InstallTarget } from '../native/install';
import { SetupPage } from '../pages/SetupPage';
import { SpeakerList, type Stock } from '../native/gatewayList';
import { GATEWAY_PREF, gatewayHeld, pinned } from '../native/gatewayPref';
import { AddressPage, answers, HomeSkeleton, stillThere } from './gatewayParts';

// The app's way in. The web page is served by a speaker and reaches every other one through
// it. Here the last gateway is just one candidate alongside the current network's speakers.
const WELCOMED_PREF = 'soundtap.welcomed';
// How long the search shows rows still being looked for.
const PATIENCE_MS = 6000;
const CHECK_MS = 15000;
const SCAN_AFTER_MS = 1500;
// Once the phone may use the network, a speaker that runs SoundTap answers within this: until
// then the page that asked for it stays, so the search does not flash by before the home page.
const SETTLE_MS = 2000;

// A development build may skip the mDNS searches, so it never finds the owner's own
// speakers; the scan of the phone's own /24 still runs (on an emulator, its virtual network,
// where a fake Bose speaker answers).
const noMdns = process.env['EXPO_PUBLIC_SOUNDTAP_NO_MDNS'] === '1';

// Recheck on resume and while visible. A Wi-Fi to Wi-Fi move can leave the connection
// type unchanged, and a speaker can go back to Bose without a network change at all. Not while
// an install wizard holds the gateway (gatewayHeld).
function useNetwork(active: string | null, restart: () => void): void {
  // A check that began before the wizard opened ends here too.
  const lost = useEffectEvent(() => {
    if (!gatewayHeld()) restart();
  });
  useEffect(() => {
    if (pinned) return undefined;
    const watch = stillThere(active, lost, getIpAddressAsync);
    const check = () => {
      if (AppState.currentState === 'active' && !gatewayHeld())
        void watch.check().catch(() => undefined);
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

// A speaker on its own setup network: it has no Wi-Fi yet (the install wizard ends there).
const onSetupNetwork = (origin: string): boolean => new URL(origin).hostname === SOUNDTAP_AP;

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
  // The search had its time to find a speaker before it shows.
  settled: () => void;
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
  let settle: ReturnType<typeof setTimeout> | undefined;
  // The system's question may stay open for as long as the owner likes: count from its answer.
  const answered = (): void => {
    settle = setTimeout(tell.settled, SETTLE_MS);
  };
  if (noMdns) answered();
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
          if (done) return;
          tell.access(value);
          answered();
        },
      });
  const add = (item: Stock): void => {
    // A model whose package is not the ordinary one is not offered (ADR 0133).
    if (done || !item.speaker || !installable(item.speaker)) return;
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
    clearTimeout(settle);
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
  const [settled, setSettled] = useState(false);
  // This round began on the page that says the network is not allowed.
  const [resumed, setResumed] = useState(false);
  const restart = (): void => {
    setStock([]);
    setSlow(false);
    setStale(null);
    setAccess('unknown');
    setSettled(false);
    setResumed(false);
    setActive(null);
    setRound((n) => n + 1);
  };
  useNetwork(active, restart);
  // The search was denied the network. The owner may have allowed it since: in the settings, or
  // on iOS's own question, which counts as denied while it stays open for long.
  const resume = useEffectEvent(() => {
    restart();
    setResumed(true);
  });
  const denied = access === 'denied';
  useEffect(() => {
    if (!denied) return undefined;
    const state = AppState.addEventListener('change', (now) => {
      if (now === 'active') resume();
    });
    return () => state.remove();
  }, [denied]);
  const forget = (): void => {
    removePref(GATEWAY_PREF);
    removePref(PREF.rooms);
    setStale(null);
  };
  // A speaker's setup network is not where the app finds it next time: it is gone once the
  // speaker is on the Wi-Fi. The speaker used last and its rooms stay kept meanwhile.
  const connect = (origin: string): void => {
    if (!onSetupNetwork(origin)) {
      if (origin !== readPref(GATEWAY_PREF)) forget();
      writePref(GATEWAY_PREF, origin);
    }
    setGateway(origin);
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
      settled: () => setSettled(true),
      stock: setStock,
    });
  }, [active, searching, round]);
  const first = round === 0;
  return {
    active,
    slow,
    stock,
    // The answer of the round before stays on screen while this one asks again.
    access: resumed && !settled ? 'denied' : access,
    connect,
    stale,
    forget,
    restart,
    // The first search is still within the time it has before it shows itself.
    settling: first && !settled && access !== 'denied',
    // The speaker used last is still asked at start.
    returning: first && !!readPref(GATEWAY_PREF) && !stale && !slow,
  };
}

// Draws the app once a gateway is known; until then the welcome (very first start), then the
// search.
type Intro = 'welcome' | 'permission' | 'asked' | null;

function Introduction({
  at,
  go,
}: {
  readonly at: Intro;
  readonly go: (to: Intro) => void;
}): ReactElement {
  if (at === 'welcome') return <Welcome onNext={() => go('permission')} />;
  return (
    <Permission
      waiting={at === 'asked'}
      onNext={() => {
        writePref(WELCOMED_PREF, '1');
        go('asked');
      }}
    />
  );
}

export function Gateway({ children }: { readonly children: ReactNode }): ReactElement {
  const [intro, setIntro] = useState<Intro>(() =>
    pinned || readPref(GATEWAY_PREF) || readPref(WELCOMED_PREF) ? null : 'welcome'
  );
  const [installing, setInstalling] = useState<InstallTarget | null>(null);
  const [typing, setTyping] = useState(false);
  const searching = intro === null || intro === 'asked';
  const { active, slow, stock, access, connect, stale, forget, restart, settling, returning } =
    useGateway(searching && installing === null && !typing);
  if (active) {
    if (pinned) setGateway(pinned);
    // There the app opens on choosing its Wi-Fi, as the speaker's own page does; once the
    // speaker and the phone are on the Wi-Fi, the move starts the search again.
    if (onSetupNetwork(active)) return <SetupPage />;
    return <View style={{ flex: 1 }}>{children}</View>;
  }
  // Asked for the network, the page stays under the system's question and until a speaker had
  // its time to answer.
  if (!searching || (intro === 'asked' && settling))
    return <Introduction at={intro} go={setIntro} />;
  // Set up before: at start, the home page's skeleton while the speaker used last is asked. A
  // search started again (Search again, the speaker lost) shows itself.
  if (returning) return <HomeSkeleton />;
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
            expectTrial('self');
            connect(origin);
          }}
        />
      )}
    </ScrollView>
  );
}
