// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { isValidElement, type ReactNode } from 'react';
import type { WidgetTaskHandlerProps } from 'react-native-android-widget';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { onWidget } from './handler';
import { chosenSpeaker, chooseSpeaker } from './store';

// What the home screen shows and what a tap asks of the speaker, from Android's message to
// the drawing. The library's own drawing is Android's: here a widget is its tree.

const phone = vi.hoisted(() => ({
  kept: new Map<string, string>(),
  widgets: [] as { widgetName: string; widgetId: number; height: number }[],
  drawn: [] as { widgetId: number; tree: unknown }[],
}));
vi.mock('react-native-android-widget', () => ({
  FlexWidget: 'flex',
  ImageWidget: 'image',
  OverlapWidget: 'overlap',
  SvgWidget: 'drawing',
  TextWidget: 'text',
  getWidgetInfo: async (name: string) =>
    Promise.resolve(phone.widgets.filter((w) => w.widgetName === name)),
  requestWidgetUpdateById: async ({
    widgetId,
    renderWidget,
  }: {
    widgetId: number;
    renderWidget: (info: unknown) => { light: unknown };
  }) => {
    const info = phone.widgets.find((w) => w.widgetId === widgetId);
    phone.drawn.push({ widgetId, tree: renderWidget(info).light });
    return Promise.resolve();
  },
}));
vi.mock('@react-native-async-storage/async-storage', () => ({
  default: {
    getItem: async (key: string) => Promise.resolve(phone.kept.get(key) ?? null),
    setItem: async (key: string, value: string) => Promise.resolve(phone.kept.set(key, value)),
    removeItem: async (key: string) => Promise.resolve(phone.kept.delete(key)),
    getAllKeys: async () => Promise.resolve([...phone.kept.keys()]),
  },
}));
// The tokens take the phone's insets once, and a widget's work can run before there is a
// screen: one read here would put the app under the notch (native/whenMeasured.tsx).
vi.mock('../../ui/tokens', () => {
  throw new Error('a widget read the tokens');
});
vi.mock('../../lib/origin', async () => import('../../lib/origin.native'));
vi.mock('../../lib/storage', async (web) => ({
  ...(await web<object>()),
  hydratePrefs: async () => Promise.resolve(),
}));

type Props = Record<string, unknown> & { children?: ReactNode };
// Every element of a drawing, with the components in it called as the library calls them.
function elements(node: unknown): { type: string; props: Props }[] {
  if (Array.isArray(node)) return node.flatMap(elements);
  if (!isValidElement<Props>(node)) return [];
  const { type, props } = node;
  if (typeof type === 'function') return elements(Reflect.apply(type, undefined, [props]));
  return [{ type, props }, ...elements(props.children)];
}
const said = (tree: unknown) =>
  elements(tree)
    .filter((e) => e.type === 'text')
    .map((e) => e.props['text']);
const drawings = (widgetId: number) =>
  phone.drawn.filter((d) => d.widgetId === widgetId).map((d) => d.tree);
const last = (widgetId: number) => drawings(widgetId).at(-1);

const STATION = { source: 'TUNEIN', station: 'FIP', stationId: 's1', playStatus: 'PLAY_STATE' };
const PRESETS = [
  { slot: 1, name: 'Radio Paradise', stationId: 's2', source: 'TUNEIN' },
  { slot: 4, name: 'FIP', stationId: 's1', source: 'TUNEIN', logo: 'http://logos/fip.png' },
];
let asked: string[] = [];
let now: Record<string, unknown> = {};
let away = false;
let unlisted = false;

// A logo. Node's Response hands out Node's Blob, which jsdom's FileReader refuses as not its
// own; covers.ts takes that for a picture that did not come, keeps none and asks again. On the
// phone, fetch and FileReader are React Native's, one pair; here the picture is jsdom's Blob.
const logo = () =>
  Object.assign(new Response(null, { headers: { 'Content-Type': 'image/png' } }), {
    blob: async () => Promise.resolve(new Blob(['png'], { type: 'image/png' })),
  });

function answer(url: string, method: string): Response {
  if (url.startsWith('http://logos/')) return logo();
  if (url.includes('tunein.com')) return new Response('', { status: 404 });
  if (away) throw new TypeError('no answer');
  const path = new URL(url).pathname;
  if (method === 'POST') {
    now = path.endsWith('/stop') ? { source: 'STANDBY', standby: true } : STATION;
    return Response.json({});
  }
  if (path === '/api/devices') {
    if (unlisted) return new Response('', { status: 503 });
    return Response.json({
      devices: [{ id: 'a', name: 'Kitchen', model: 'SoundTouch 20', self: true }],
    });
  }
  return Response.json(path.endsWith('/presets') ? PRESETS : now);
}

const LARGE = { widgetName: 'Presets', widgetId: 1, height: 202 };
const SMALL = { widgetName: 'Player', widgetId: 2, height: 90 };
const send = async (rest: Partial<WidgetTaskHandlerProps>, widget = LARGE) =>
  onWidget({
    widgetAction: 'WIDGET_CLICK',
    widgetInfo: {
      ...widget,
      width: 373,
      screenInfo: {
        screenHeightDp: 900,
        screenWidthDp: 411,
        density: 2.6,
        densityDpi: 420,
        fontScale: 1,
      },
    },
    renderWidget: () => undefined,
    ...rest,
  });

beforeEach(() => {
  phone.kept.clear();
  phone.drawn = [];
  phone.widgets = [LARGE, SMALL];
  asked = [];
  now = { source: 'STANDBY', standby: true };
  away = false;
  unlisted = false;
  localStorage.clear();
  localStorage.setItem('soundtap.gateway', 'http://kitchen');
  vi.stubGlobal('fetch', async (input: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    asked.push(`${method} ${input.replace('http://kitchen', '')}`);
    return Promise.resolve().then(() => answer(input, method));
  });
});

describe('a widget on the home screen', () => {
  it('shows the presets with the speaker while nothing plays', async () => {
    await send({ widgetAction: 'WIDGET_ADDED' });
    expect(said(last(1))).toEqual(
      expect.arrayContaining(['Radio Paradise', 'FIP', 'Empty', 'Kitchen', 'Standby'])
    );
    expect(said(last(2))).toEqual(['Kitchen', 'Standby']);
  });

  it('starts a preset on a tap, and says so before the speaker has answered', async () => {
    await send({ widgetAction: 'WIDGET_ADDED' });
    phone.drawn = [];
    await send({ clickAction: 'PRESET', clickActionData: { index: 3 } });
    expect(asked).toContain('POST /api/devices/a/api/play/4');
    expect(said(drawings(1)[0])).toContain('Kitchen · Connecting…');
    expect(said(last(1))).toContain('Kitchen · TuneIn');
    // Both widgets of the speaker say the same.
    expect(said(last(2))).toEqual(['FI', 'FIP', 'Kitchen · TuneIn']);
  });

  it('stops what plays, and then shows the speaker again', async () => {
    now = STATION;
    await send({ widgetAction: 'WIDGET_ADDED' });
    await send({ clickAction: 'BUTTON' }, SMALL);
    expect(asked).toContain('POST /api/devices/a/api/stop');
    expect(said(last(2))).toEqual(['Kitchen', 'Standby']);
  });

  it('keeps the presets of a speaker that does not answer, and says that it does not', async () => {
    await send({ widgetAction: 'WIDGET_ADDED' });
    away = true;
    await send({ widgetAction: 'WIDGET_UPDATE' });
    expect(said(last(1))).toEqual(
      expect.arrayContaining(['Radio Paradise', 'Kitchen', 'Not responding'])
    );
  });

  it('stays with the speaker last used in the app when the list does not come', async () => {
    localStorage.setItem('soundtap.device', 'b');
    unlisted = true;
    await send({ clickAction: 'PRESET', clickActionData: { index: 0 } });
    expect(asked).toContain('POST /api/devices/b/api/play/1');
    expect(asked.filter((a) => /^\S+ \/api\/(?!devices)/u.test(a))).toEqual([]);
  });

  it('shows none of the presets of the speaker used before', async () => {
    localStorage.setItem('soundtap.device', 'a');
    await send({ widgetAction: 'WIDGET_ADDED' });
    localStorage.setItem('soundtap.device', 'b');
    away = true;
    await send({ widgetAction: 'WIDGET_UPDATE' });
    expect(said(last(1))).not.toContain('Radio Paradise');
  });

  it('asks to open the app before that has found a speaker', async () => {
    localStorage.clear();
    await send({ widgetAction: 'WIDGET_ADDED' });
    expect(said(last(1))).toEqual(['Open SoundTap to find your speakers']);
    expect(asked).toEqual([]);
  });

  it('asks the speaker chosen for it, and forgets that one once it is removed', async () => {
    await chooseSpeaker(1, 'b');
    await send({ clickAction: 'PRESET', clickActionData: { index: 0 } });
    expect(asked).toContain('POST /api/devices/b/api/play/1');
    expect(drawings(2)).toEqual([]);
    await send({ widgetAction: 'WIDGET_DELETED' });
    expect(await chosenSpeaker(1)).toBe('');
  });

  it('loads a logo once, and draws it over its letters', async () => {
    await send({ widgetAction: 'WIDGET_ADDED' });
    await send({ widgetAction: 'WIDGET_UPDATE' });
    expect(asked.filter((a) => a === 'GET http://logos/fip.png')).toHaveLength(1);
    const images = elements(last(1)).filter((e) => e.type === 'image');
    expect(images.map((e) => e.props['image'])).toEqual([
      expect.stringMatching(/^data:image\/png/u),
    ]);
  });
});
