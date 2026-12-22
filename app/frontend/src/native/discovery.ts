// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Finds speakers on the LAN: SoundTap ones, which publish `_soundtap._tcp` with the TXT
// strings id, name, model, fw and api (ADR 0043), and ones that still run Bose's software
// (`_soundtouch._tcp`). react-native-zeroconf browses with NsdManager on Android and Bonjour
// on iOS.

import { getIpAddressAsync } from 'expo-network';
import Zeroconf, { type Service } from 'react-native-zeroconf';
import { isSpeakerIPv4 } from '../lib/speakerAddress';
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

// An announcement is input from the LAN: its address lists and TXT record can be missing,
// whatever the module's typings say.
type Announced = Omit<Service, 'ipv4' | 'addresses' | 'txt'> &
  Partial<Pick<Service, 'ipv4' | 'addresses' | 'txt'>>;

// soundtapd's registry and device proxy are IPv4 only (ADR 0043), and so is the app. Take the
// first IPv4 address of either list that is in the scope of lib/speakerAddress.ts, so one out
// of scope never hides a usable one.
function ipv4Of(s: Announced): string | null {
  return [...(s.ipv4 ?? []), ...(s.addresses ?? [])].find(isSpeakerIPv4) ?? null;
}

function speakerOf(s: Announced): FoundSpeaker | null {
  const ip = ipv4Of(s);
  if (!ip || !Number.isInteger(s.port) || s.port < 1 || s.port > 65535) return null;
  return {
    service: s.name,
    ip,
    port: s.port,
    id: s.txt?.['id'] ?? '',
    name: s.txt?.['name'] || s.name,
    model: s.txt?.['model'] ?? '',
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
  void zc
    .checkLocalNetworkAccess({ type })
    .catch((): Access => 'unknown')
    .then((a) => {
      if (stopped) return;
      onAccess?.(a);
      // The owner refused: a scan would only fail, and the screen says how to allow it.
      if (a === 'denied') return;
      zc.scan({ type, protocol: 'tcp', domain: 'local.' });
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
      const ip = ipv4Of(s);
      if (ip) onFound({ service: s.name, ip });
    },
    onLost
  );
}

const SCAN_AT_ONCE = 16;
const SCAN_MS = 1500;

// Re-read the phone address on every fallback. A Bose announcement does not guarantee
// that SoundTap announcements make it through too, so check both endpoints. Only a private
// network's /24 is scanned; SCAN_AT_ONCE workers share it, so one slow host holds up only
// its own worker.
export async function scanNetwork(
  onFound: (ip: string, speaker: StockSpeaker) => void,
  probe: (origin: string, ms: number) => Promise<void>,
  cancelled: () => boolean
): Promise<void> {
  let own: string;
  try {
    own = await getIpAddressAsync();
  } catch {
    return;
  }
  if (!isSpeakerIPv4(own) || !/^(?:10\.|172\.(?:1[6-9]|2\d|3[01])\.|192\.168\.)/u.test(own)) return;
  const net = own.slice(0, own.lastIndexOf('.'));
  const hosts = Array.from({ length: 254 }, (_, i) => `${net}.${i + 1}`).filter((h) => h !== own);
  const worker = async (): Promise<void> => {
    for (let ip = hosts.shift(); ip !== undefined && !cancelled(); ip = hosts.shift()) {
      // eslint-disable-next-line no-await-in-loop -- each worker probes one host at a time
      await Promise.all([
        probe(`http://${ip}`, SCAN_MS),
        stockInfo(ip, SCAN_MS).then((speaker) => {
          if (speaker && !cancelled()) onFound(ip, speaker);
        }),
      ]);
    }
  };
  await Promise.all(Array.from({ length: SCAN_AT_ONCE }, worker));
}
