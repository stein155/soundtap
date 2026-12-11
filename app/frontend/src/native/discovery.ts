// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Finds speakers on the LAN: SoundTap ones, which publish `_soundtap._tcp` with the TXT
// strings id, name, model, fw and api (ADR 0043), and ones that still run Bose's software
// (`_soundtouch._tcp`). react-native-zeroconf browses with NsdManager on Android and Bonjour
// on iOS.

import { getIpAddressAsync } from 'expo-network';
import Zeroconf, { type Service } from 'react-native-zeroconf';
import { stockInfo, type StockSpeaker } from '../lib/install/stock';
// Where a speaker answers: its IPv4 address and HTTP port.
export interface Target {
  ip: string;
  port: number;
}

export interface FoundSpeaker extends Target {
  service: string;
  id: string;
  name: string;
  model: string;
}

// soundtapd's registry and device proxy are IPv4 only (ADR 0043), and so is the app.
function speakerOf(s: Service): FoundSpeaker | null {
  const ip = s.ipv4?.[0] ?? s.addresses?.find((a) => /^\d+\.\d+\.\d+\.\d+$/.test(a));
  if (!ip || !s.port) return null;
  return {
    service: s.name,
    ip,
    port: s.port,
    id: s.txt?.id ?? '',
    name: s.txt?.name || s.name,
    model: s.txt?.model ?? '',
  };
}

export interface BrowseHandlers {
  onFound: (s: FoundSpeaker) => void;
  onLost: (service: string) => void;
}

export type Access = 'granted' | 'denied' | 'unknown';

// One mDNS browse for a service type, until the returned function stops it. On Android 17
// and iOS the first one asks for access to the local network, which the system shows once;
// onAccess says what the owner chose.
function browseType(
  type: 'soundtap' | 'soundtouch',
  found: (s: Service) => void,
  lost: (name: string) => void,
  onAccess?: (a: Access) => void
): () => void {
  let zc: Zeroconf;
  try {
    zc = new Zeroconf();
  } catch {
    // No native module (Expo Go): nothing is found, and the address can still be typed.
    return () => undefined;
  }
  let stopped = false;
  zc.on('resolved', found);
  zc.on('remove', lost);
  zc.on('error', () => {
    /* a failed resolve: the speaker is announced again and tried again then */
  });
  zc.checkLocalNetworkAccess({ type })
    .catch((): Access => 'unknown')
    .then((a) => {
      if (stopped) return;
      onAccess?.(a);
      zc.scan(type, 'tcp', 'local.');
    });
  return () => {
    stopped = true;
    zc.stop();
    zc.removeDeviceListeners();
  };
}

// browse looks for SoundTap speakers until the returned function stops it.
export function browse({
  onFound,
  onLost,
  onAccess,
}: BrowseHandlers & { onAccess?: (a: Access) => void }): () => void {
  return browseType(
    'soundtap',
    (s) => {
      const found = speakerOf(s);
      if (found) onFound(found);
    },
    onLost,
    onAccess
  );
}

// A speaker that still runs Bose's software: Bose announces `_soundtouch._tcp` with the
// address of its API (port 8090). Its name and model come from that API (stockInfo).
export interface StockFound {
  service: string;
  ip: string;
}

export function browseStock({
  onFound,
  onLost,
}: {
  onFound: (s: StockFound) => void;
  onLost: (service: string) => void;
}): () => void {
  return browseType(
    'soundtouch',
    (s) => {
      const ip = s.ipv4?.[0] ?? s.addresses?.find((a) => /^\d+\.\d+\.\d+\.\d+$/.test(a));
      if (ip) onFound({ service: s.name, ip });
    },
    onLost
  );
}

// When mDNS finds no Bose speaker (not every network passes it on), the app asks every
// address of the phone's own /24 network for Bose's /info on 8090, as the installer does.
// Read-only; SoundTap itself does not answer there. Stops when cancelled() holds.
const SCAN_AT_ONCE = 32;
const SCAN_MS = 1500;

export async function scanStock(
  onFound: (ip: string, speaker: StockSpeaker) => void,
  cancelled: () => boolean
): Promise<void> {
  let own: string;
  try {
    own = await getIpAddressAsync();
  } catch {
    return;
  }
  const m = /^(?<net>(?:10|172|192)\.\d{1,3}\.\d{1,3})\.(?<host>\d{1,3})$/u.exec(own);
  const net = m?.groups?.['net'];
  if (!net) return;
  const hosts = Array.from({ length: 254 }, (_, i) => `${net}.${i + 1}`).filter((h) => h !== own);
  for (let i = 0; i < hosts.length && !cancelled(); i += SCAN_AT_ONCE) {
    await Promise.all(
      hosts.slice(i, i + SCAN_AT_ONCE).map(async (ip) => {
        const speaker = await stockInfo(ip, SCAN_MS);
        if (speaker && !cancelled()) onFound(ip, speaker);
      })
    );
  }
}
