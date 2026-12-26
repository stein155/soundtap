// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Bose's own software on a speaker that does not run SoundTap yet, as the installer script
// (docs/installer/install.sh) talks to it: its web API on port 8090 and, in setup mode, its
// update page on port 17008. The app's install wizard (native/install) drives these.

// The update feed on main: it names an old release, and is used only when the newest release's
// own feed cannot be found (newestFeed in native/install/stu, install.sh FEED).
export const FEED = 'https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch';

// Where a speaker in setup mode answers: a SoundTouch 20 on 192.168.1.1, the others on
// 192.0.2.1 (docs/owners/install.md, "Put the speaker in setup mode").
export const SETUP_GATEWAYS = ['192.0.2.1', '192.168.1.1'] as const;

// Where SoundTap answers on its own setup network, which it opens while it has no Wi-Fi.
export const SOUNDTAP_AP = '192.168.42.1';

// The ports, as on every speaker. Tests point them at a fake speaker (as install.sh's
// SOUNDTAP_STOCK_PORT and SOUNDTAP_WEB_PORT do).
export const ports = { stock: 8090, upload: 17008, web: 80 };

export const stockBase = (ip: string): string => `http://${ip}:${ports.stock}`;
export const uploadURL = (ip: string): string => `http://${ip}:${ports.upload}/update.html`;
export const webBase = (ip: string): string =>
  ports.web === 80 ? `http://${ip}` : `http://${ip}:${ports.web}`;

export type UpdateState =
  'idle' | 'checking' | 'downloading' | 'authenticating' | 'installing' | 'completed';

export interface UpdateStatus {
  state: UpdateState;
  percent: number;
}

export interface StockSpeaker {
  name: string;
  type: string;
  deviceID: string;
  // The network chip as /info names it: "sm2" on a Series III. A speaker's own search
  // (GET /api/stock) does not give it.
  moduleType?: string | undefined;
  // SoundTap has not run on this model yet (ADR 0146): it asks once more before the install.
  untested?: boolean | undefined;
}

// Which models SoundTap goes onto, as a speaker's own search decides it
// (app/internal/web/stock.go): the tested ones and, with a question more, the untested ones of
// ADR 0146. Any other model is offered nothing.
const isSm2 = (moduleType = ''): boolean => moduleType.toLowerCase() === 'sm2';
const isUntested = (type: string, moduleType: string): boolean =>
  type === 'SoundTouch 30' || (type === 'SoundTouch 20' && isSm2(moduleType));
export const installable = ({ type }: StockSpeaker): boolean =>
  ['SoundTouch 10', 'SoundTouch 20', 'SoundTouch 30', 'SoundTouch 300'].includes(type) ||
  type.includes('Wireless Link');

// The ids an untested speaker can have in an update feed; none for a tested one. A SoundTouch 30
// whose network chip is not known is either of two.
export function untestedBoards({ type, moduleType, untested }: StockSpeaker): readonly string[] {
  if (untested !== true) return [];
  if (type === 'SoundTouch 20') return ['0x093B'];
  if (moduleType === undefined) return ['0x0924', '0x093C'];
  return [isSm2(moduleType) ? '0x093C' : '0x0924'];
}

// The ids of the speakers an update feed is for.
export const feedBoards = (xml: string): string[] =>
  [...xml.matchAll(/<DEVICE\s[^>]*\bID="(?<id>0x[0-9A-Fa-f]+)"/gu)].map(
    (m) => `0x${(m.groups?.['id'] ?? '').slice(2).toUpperCase()}`
  );

const STATES: readonly UpdateState[] = [
  'idle',
  'checking',
  'downloading',
  'authenticating',
  'installing',
  'completed',
];

const tag = (xml: string, name: string): string =>
  new RegExp(`<${name}>([^<]*)</${name}>`, 'u').exec(xml)?.[1]?.trim() ?? '';

// The state's name as the reply gives it, in any of Bose's three forms.
function stateWord(xml: string): string {
  const forms = [
    /<state>(?<v>[A-Za-z]+)<\/state>/u,
    /state\s*=\s*"(?<v>[A-Za-z]+)"/u,
    /<state\s+value\s*=\s*"(?<v>[A-Za-z]+)"/u,
    /(?<v>idle|downloading|authenticating|installing|completed|checking)/iu,
  ];
  for (const form of forms) {
    const v = form.exec(xml)?.groups?.['v'];
    if (v) return v;
  }
  return '';
}

// A swUpdateQuery reply: its state and percentComplete. Null when it names no state.
export function parseUpdate(xml: string): UpdateStatus | null {
  const word = stateWord(xml);
  const state = STATES.find((s) => s === word.toLowerCase());
  if (!state) return null;
  const pct = Number(/percentComplete[^0-9<]*(?<n>\d+)/u.exec(xml)?.groups?.['n'] ?? 0);
  return { state, percent: Math.min(100, Math.max(0, pct)) };
}

// An /info reply: the speaker's name, model, network chip and board id.
export function parseInfo(xml: string): StockSpeaker | null {
  const deviceID = /deviceID\s*=\s*"(?<id>[^"]+)"/u.exec(xml)?.groups?.['id'] ?? '';
  const name = tag(xml, 'name');
  if (!deviceID && !name) return null;
  const type = tag(xml, 'type');
  const moduleType = tag(xml, 'moduleType');
  return {
    name,
    type,
    deviceID,
    ...(moduleType && { moduleType }),
    ...(isUntested(type, moduleType) && { untested: true }),
  };
}

// A /clockTime reply's UTC seconds, or null.
export function parseClock(xml: string): number | null {
  const s = /utcTime\s*=\s*"(?<t>\d+)"/u.exec(xml)?.groups?.['t'];
  return s === undefined ? null : Number(s);
}

// The speaker fetches SoundTap over https, which fails while its clock is wrong: within five
// minutes of the phone's is right (install.sh wait_clock).
export const clockRight = (speakerSeconds: number, nowMs: number): boolean =>
  Math.abs(speakerSeconds - nowMs / 1000) <= 300;

async function text(url: string, init: RequestInit = {}, ms = 4000): Promise<string | null> {
  const c = new AbortController();
  const timer = setTimeout(() => c.abort(), ms);
  try {
    const r = await fetch(url, { ...init, signal: c.signal });
    return r.ok ? await r.text() : null;
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

export async function stockInfo(ip: string, ms?: number): Promise<StockSpeaker | null> {
  const xml = await text(`${stockBase(ip)}/info`, {}, ms);
  return xml === null ? null : parseInfo(xml);
}

export async function stockClock(ip: string): Promise<number | null> {
  const xml = await text(`${stockBase(ip)}/clockTime`);
  return xml === null ? null : parseClock(xml);
}

// Asks Bose's software to install from the feed. True when it took the request.
export async function startInstall(ip: string, feed = FEED): Promise<boolean> {
  const body = await text(
    `${stockBase(ip)}/swUpdateStart`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'text/plain' },
      body: `<swUpdateStart indexUrl="${feed}"/>`,
    },
    15000
  );
  return body !== null && !body.includes('<error');
}

export async function updateStatus(ip: string): Promise<UpdateStatus | null> {
  const xml = await text(`${stockBase(ip)}/swUpdateQuery`);
  return xml === null ? null : parseUpdate(xml);
}

// Whether SoundTap answers at the address (the install is done).
export async function runsSoundTap(ip: string): Promise<boolean> {
  const body = await text(`${webBase(ip)}/api/version`);
  return body?.includes('"api"') ?? false;
}

// The id of the speaker SoundTap answers for at this origin (webBase); empty when it does not say.
export async function soundTapId(origin: string): Promise<string> {
  const body = await text(`${origin}/api/info`);
  return /"id"\s*:\s*"(?<id>[^"]+)"/u.exec(body ?? '')?.groups?.['id'] ?? '';
}

// Whether Bose's update page answers: the speaker is in setup mode, or takes uploads on
// its Wi-Fi address.
export async function uploadOpen(ip: string): Promise<boolean> {
  return (await text(uploadURL(ip), {}, 3000)) !== null;
}
