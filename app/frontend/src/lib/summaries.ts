// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { TranslateFn } from './i18n';
import type { BassCaps, NetworkInfo } from './types';
import type { BluetoothStatus } from './api';

// The one-line values settings rows show while closed.

// The paired devices by name, or "No devices paired".
export function bluetoothSummary(status: BluetoothStatus, t: TranslateFn): string {
  const devices = status.devices ?? [];
  return devices.length > 0 ? devices.map((d) => d.name || d.address).join(', ') : t('btNone');
}

// "Ethernet", the Wi-Fi network's name, or a dash.
export function networkSummary(network: NetworkInfo | null, t: TranslateFn): string {
  return network?.type === 'ethernet' ? t('ethernetLabel') : network?.ssid || '—';
}

// Stock's Wireless Link has no bass control: its range is 0..0.
export const hasBass = (caps: BassCaps): boolean => caps.min < caps.max;
