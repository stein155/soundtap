// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { absolute, gatewayIs } from './origin';
import { PREF, readPref, removePref, writePref } from './storage';

// The speaker this page drives, by its id: the serving speaker passes a request on to it
// (/api/devices/{id}/), so the browser still resolves only the one name it was opened on.
// Empty until one is known. The one chosen last is kept per browser: it is a viewer's
// choice, not a setting.
let device = readPref(PREF.device) ?? '';

export function rememberedDevice(): string {
  return readPref(PREF.device) ?? '';
}

export function setTargetDevice(id: string): void {
  device = id;
  if (id) writePref(PREF.device, id);
  else removePref(PREF.device);
}

// followDevice points the page at a speaker without remembering it: the leader of the chosen
// room while it is grouped elsewhere, or another speaker while the chosen one is away.
export function followDevice(id: string): void {
  device = id;
}

// apiURL resolves an absolute-path API route. The API is always same-origin: soundtapd
// serves the UI and the API on :80. The device list is the household's: whichever speaker
// serves the page answers it.
//
// `speaker` names the speaker explicitly; left out, it is the one the page is pointed at. The
// home screen shows every speaker at once, so a room that is not the selected one still
// has to be stopped, started and turned up without first becoming the selected one.
export function apiURL(path: string, speaker: string = device): string {
  if (speaker && path.startsWith('/api/') && path !== '/api/devices') {
    return `/api/devices/${encodeURIComponent(speaker)}${path}`;
  }
  return path;
}

// One id per user action. iOS sends a write on a kept-alive connection the speaker
// may have dropped and fails it as a network error without retrying; we send it once more
// under the same id, and a speaker that did act on the first try answers from that one.
// Not crypto.randomUUID: a page on http://soundtap.local is no secure context.
const REQUEST_HEADER = 'X-SoundTap-Request';

function requestID(): string {
  return Math.random().toString(36).slice(2) + Date.now().toString(36);
}

// The speaker holds these until someone presses one of its keys (ADR 0055): they
// install firmware, wipe it, take it off the network, read its memory or let the home
// network read its crash traces. Matches soundtapd's needsPress.
const PRESS_ROUTES = [
  // Updates the speaker fetches are signed and need no press, an older release included;
  // every install upload needs one, signed or not (ADR 0048).
  /^POST \/api\/(?:factory-reset|restore|reboot|wifi|setup|pair|bco\/firmware|bluetooth\/(?:clear|forget)|crash-report\/enable|trial\/back)$/u,
  /^POST \/api\/firmware\?(?:.*&)?install=1(?:&|$)/u,
  /^DELETE \/api\/pair\/[^/?]+$/u,
  /^GET \/api\/debug(?:\/|\?|$)/u,
];

// How long the speaker waits for that press (web.ConfirmWindow), and how long a request
// to such a route with little work after the press may therefore take before the answer.
export const PRESS_WINDOW_MS = 60000;
export const PRESS_TIMEOUT_MS = PRESS_WINDOW_MS + 15000;

const routeOf = (method: string, url: string): string =>
  `${method.toUpperCase()} ${url.replace(/^\/api\/devices\/[^/]+(?=\/api\/)/u, '')}`;

export function needsPress(method: string, url: string): boolean {
  const route = routeOf(method, url);
  return PRESS_ROUTES.some((re) => re.test(route));
}

// A Wi-Fi join from a phone on the setup network goes ahead without the press (ADR 0144), and
// only the speaker knows whether this one does: its prompt waits until the speaker says so.
const mayGoWithoutPress = (method: string, url: string): boolean =>
  routeOf(method, url) === 'POST /api/wifi';

// pending: the request may need no press, and the speaker has not said it waits for one yet;
// nothing shows.
export type PressPhase = 'pending' | 'waiting' | 'confirmed' | 'expired';

// One request that asks for a press: the speaker it goes to ('' is the one that served the
// page, any other id one reached through its proxy, apiURL) and where its press stands.
export interface PressWait {
  readonly id: number;
  readonly speaker: string;
  readonly phase: PressPhase;
}

const PRESS_SLACK_MS = 5000;

// How long the page says how a wait ended.
export const PRESS_RESULT_MS = 4000;

const pressWaits: PressWait[] = [];
const pressListeners = new Set<(waits: readonly PressWait[]) => void>();
let pressCount = 0;

const notifyPress = () => pressListeners.forEach((fn) => fn([...pressWaits]));

// pressSpeaker is the speaker a request to url goes to, as apiURL names it.
export function pressSpeaker(url: string): string {
  const m = /^\/api\/devices\/(?<id>[^/]+)\/api\//u.exec(url);
  const id = m?.groups?.['id'];
  return id === undefined ? '' : decodeURIComponent(id);
}

// onPressWait tells fn which requests ask for a key press, newest last; none while there is
// nothing to say.
export function onPressWait(fn: (waits: readonly PressWait[]) => void): () => void {
  pressListeners.add(fn);
  fn([...pressWaits]);
  return () => {
    pressListeners.delete(fn);
  };
}

function dropPress(id: number): void {
  const at = pressWaits.findIndex((w) => w.id === id);
  if (at < 0) return;
  pressWaits.splice(at, 1);
  notifyPress();
}

// showPress says a pending request waits for the press after all: the speaker said so.
export function showPress(id: number): void {
  const at = pressWaits.findIndex((w) => w.id === id);
  const wait = pressWaits[at];
  if (wait?.phase !== 'pending') return;
  pressWaits[at] = { ...wait, phase: 'waiting' };
  notifyPress();
}

// settlePress says how a waiting request's press ended, for a moment, and then drops it.
export function settlePress(id: number, phase: 'confirmed' | 'expired'): void {
  const at = pressWaits.findIndex((w) => w.id === id);
  const wait = pressWaits[at];
  if (wait?.phase !== 'waiting') return;
  pressWaits[at] = { ...wait, phase };
  notifyPress();
  setTimeout(() => dropPress(id), PRESS_RESULT_MS);
}

const isResponse = (answer: object): answer is Response =>
  'clone' in answer && typeof answer.clone === 'function';

// What an answer says about the press: a fetch Response or an upload's outcome. Success
// means it was held, not_confirmed that the window ended; anything else says nothing.
async function pressResult(answer: unknown): Promise<'confirmed' | 'expired' | null> {
  if (typeof answer !== 'object' || answer === null) return null;
  const { status, body } = answer as { status?: unknown; body?: unknown };
  if (typeof status !== 'number') return null;
  if (status >= 200 && status < 300) return 'confirmed';
  if (status !== 403) return null;
  // Not instanceof Response: the app's fetch answers with a class of its own.
  const text = isResponse(answer) ? await answer.clone().text() : String(body);
  return text.includes('"not_confirmed"') ? 'expired' : null;
}

// whilePress runs a request and, if it needs a key press on the speaker, says so until the
// speaker's answer or its state (PressPrompt) says how the press ended, or its window ends.
export async function whilePress<T>(
  method: string,
  url: string,
  run: () => Promise<T>
): Promise<T> {
  if (!needsPress(method, url)) return run();
  pressCount += 1;
  const id = pressCount;
  pressWaits.push({
    id,
    speaker: pressSpeaker(url),
    phase: mayGoWithoutPress(method, url) ? 'pending' : 'waiting',
  });
  notifyPress();
  const stillOpen = () =>
    pressWaits.some((w) => w.id === id && (w.phase === 'waiting' || w.phase === 'pending'));
  // Nothing heard by then: stop asking, and claim nothing about a request still open. The
  // speaker's window starts after this one, so its answer gets a moment to arrive.
  const timer = setTimeout(() => {
    if (stillOpen()) dropPress(id);
  }, PRESS_WINDOW_MS + PRESS_SLACK_MS);
  let result: 'confirmed' | 'expired' | null = null;
  try {
    const answer = await run();
    result = await pressResult(answer);
    return answer;
  } finally {
    clearTimeout(timer);
    // A pending request the speaker never held went ahead without the press: nothing to say.
    const shown = pressWaits.some((w) => w.id === id && w.phase === 'waiting');
    if (result && shown) settlePress(id, result);
    // Ended without saying how: a prompt still open goes, one already settled stays its
    // moment.
    else if (stillOpen()) dropPress(id);
  }
}

// Whether a request failed for want of a connection, not by an answer: a browser's fetch throws
// a TypeError then, the app's (Expo's) an Error of its own that starts like this.
export const noConnection = (err: unknown): boolean =>
  err instanceof TypeError || (err instanceof Error && err.message.startsWith('fetch failed: '));

// The app's gateway refused a request under an id: when that id is its own (origin.native.ts),
// absolute leaves it out from here on and the request is to be sent again. The answer is read
// for that, and handed on as it was. A page has no gateway and is never asked again.
async function unknownToItself(url: string, answer: Response): Promise<Response | null> {
  const speaker = pressSpeaker(url);
  if (answer.status !== 404 || speaker === '' || absolute(url) === url) return answer;
  const body = await answer.text().catch(() => '');
  if (body.includes('"unknown device"') && (await gatewayIs(speaker))) return null;
  return new Response(body, { status: 404, headers: answer.headers });
}

export async function apiFetch(url: string, init: RequestInit = {}): Promise<Response> {
  const method = (init.method ?? 'GET').toUpperCase();
  const write = method !== 'GET' && method !== 'HEAD';
  const id = requestID();
  const ask = async (): Promise<Response> => {
    if (!write) return fetch(absolute(url), init);
    const headers = new Headers(init.headers);
    headers.set(REQUEST_HEADER, id);
    return fetch(absolute(url), { ...init, headers });
  };
  // Refused before it reached a speaker: asking again repeats nothing.
  const once = async (): Promise<Response> => (await unknownToItself(url, await ask())) ?? ask();
  const go = async () => {
    try {
      return await once();
    } catch (err) {
      if (!write || !noConnection(err) || init.signal?.aborted === true) throw err;
      return once();
    }
  };
  return whilePress(method, url, go);
}
