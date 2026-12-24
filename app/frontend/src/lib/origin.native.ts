// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The app's gateway: the speaker it reaches every other one through, as the web page reaches
// them through the speaker that served it (lib/base.ts apiURL). Set once one answers
// (shell/Gateway.native.tsx); until then a path goes nowhere.
let gateway = '';

// The id of a gateway that does not answer to it. SoundTap before 0.1.0-alpha.47 on a board
// without a readable serial (a SoundTouch 300) lists itself by its MAC and says "unknown device"
// to a request under it: every control of that speaker failed in an app newer than the speaker,
// its update included. It is asked without the id, as before ADR 0145.
let nameless = '';
// Ids the gateway's list showed not to be its own: asked once, not on every refusal.
const others = new Set<string>();

export function setGateway(origin: string): void {
  const next = origin.replace(/\/+$/u, '');
  if (next !== gateway) {
    nameless = '';
    others.clear();
  }
  gateway = next;
}

// A path on the gateway as a full URL; a URL that already names its host stays as it is.
export function absolute(url: string): string {
  if (!url.startsWith('/')) return url;
  const own = `/api/devices/${encodeURIComponent(nameless)}`;
  return gateway + (nameless !== '' && url.startsWith(`${own}/api/`) ? url.slice(own.length) : url);
}

const PROBE_MS = 4000;

// Whether id is the gateway itself, by its own list: only then is it asked without the id from
// here on. Another speaker the gateway does not know stays unknown.
export async function gatewayIs(id: string): Promise<boolean> {
  if (others.has(id)) return false;
  const asked = gateway;
  const stop = new AbortController();
  const timer = setTimeout(() => stop.abort(), PROBE_MS);
  const list: unknown = await fetch(`${asked}/api/devices`, { signal: stop.signal })
    .then(async (r): Promise<unknown> => r.json())
    .catch(() => null)
    .finally(() => clearTimeout(timer));
  const devices: unknown =
    typeof list === 'object' && list !== null && 'devices' in list ? list.devices : null;
  const own =
    Array.isArray(devices) &&
    devices.some(
      (d: unknown) =>
        typeof d === 'object' &&
        d !== null &&
        'id' in d &&
        d.id === id &&
        'self' in d &&
        d.self === true
    );
  if (asked !== gateway) return false;
  if (!own) {
    if (Array.isArray(devices)) others.add(id);
    return false;
  }
  nameless = id;
  return true;
}
