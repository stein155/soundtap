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
// The phone's picture loader: it fetches the picture and fails on a drawing, which it cannot
// read; what it makes of a picture is the phone's.
const read = vi.hoisted(() => ({ sizes: [] as unknown[] }));
vi.mock('expo-image-manipulator', () => ({
  SaveFormat: { PNG: 'png' },
  ImageManipulator: {
    manipulate: (url: string, size: unknown) => {
      read.sizes.push(size);
      const picture = {
        saveAsync: async () => Promise.resolve({ base64: 'cG5n' }),
        release: () => undefined,
      };
      const context = {
        renderAsync: async () => {
          const res = await fetch(url);
          if (res.headers.get('Content-Type') !== 'image/png') throw new Error('not a picture');
          return picture;
        },
        release: () => undefined,
      };
      return { ...context, resize: () => context };
    },
  },
}));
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
let sent: unknown[] = [];
let now: Record<string, unknown> = {};
let away = false;
let unlisted = false;
let drawing = false;
let attic = false;
let large = false;

// A logo, or a podcast's cover of half a megabyte.
const logo = () =>
  new Response(large ? 'p'.repeat(500_000) : 'png', {
    headers: { 'Content-Type': drawing ? 'image/svg+xml' : 'image/png' },
  });

function answer(url: string, method: string): Response {
  if (url.startsWith('http://logos/')) return logo();
  if (url.includes('tunein.com')) return new Response('', { status: 404 });
  if (away) throw new TypeError('no answer');
  const path = new URL(url).pathname;
  if (method === 'POST') {
    if (path.endsWith('/stop')) now = { source: 'STANDBY', standby: true };
    if (path.includes('/play/')) now = STATION;
    return Response.json({});
  }
  if (path === '/api/devices') {
    if (unlisted) return new Response('', { status: 503 });
    const kitchen = { id: 'a', name: 'Kitchen', model: 'SoundTouch 20', self: true };
    const other = { id: 'b', name: 'Attic', model: 'SoundTouch 10', self: false };
    return Response.json({ devices: attic ? [other, kitchen] : [kitchen] });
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
  sent = [];
  drawing = false;
  large = false;
  read.sizes = [];
  now = { source: 'STANDBY', standby: true };
  away = false;
  unlisted = false;
  attic = false;
  localStorage.clear();
  localStorage.setItem('soundtap.gateway', 'http://kitchen');
  vi.stubGlobal('fetch', async (input: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    asked.push(`${method} ${input.replace('http://kitchen', '')}`);
    if (typeof init?.body === 'string') sent.push(JSON.parse(init.body));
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

  it('pauses Spotify and resumes it, at Spotify itself', async () => {
    const song = { source: 'SPOTIFY', station: 'Road trip', track: 'Song' };
    now = { ...song, playStatus: 'PLAY_STATE' };
    await send({ widgetAction: 'WIDGET_ADDED' });
    phone.drawn = [];
    await send({ clickAction: 'BUTTON' }, SMALL);
    expect(asked).toContain('POST /api/devices/a/api/spotify/pause');
    // Said at once, before the speaker has answered.
    expect(said(drawings(2)[0]).join(' ')).toContain('Paused');
    now = { ...song, playStatus: 'PAUSE_STATE' };
    await send({ widgetAction: 'WIDGET_UPDATE' });
    await send({ clickAction: 'BUTTON' }, SMALL);
    expect(asked).toContain('POST /api/devices/a/api/spotify/resume');
    expect(asked.filter((a) => a.endsWith('/stop') || a.endsWith('/key'))).toEqual([]);
  });

  it('pauses a phone on Bluetooth with the speaker’s own key, and plays it again', async () => {
    const phoned = { source: 'BLUETOOTH', track: 'Song', canSkip: true };
    now = { ...phoned, playStatus: 'PLAY_STATE' };
    await send({ widgetAction: 'WIDGET_ADDED' });
    await send({ clickAction: 'BUTTON' }, SMALL);
    expect(asked).toContain('POST /api/devices/a/api/key');
    expect(sent).toEqual([{ key: 'PAUSE' }]);
    now = { ...phoned, playStatus: 'PAUSE_STATE' };
    await send({ widgetAction: 'WIDGET_UPDATE' });
    await send({ clickAction: 'BUTTON' }, SMALL);
    expect(sent).toEqual([{ key: 'PAUSE' }, { key: 'PLAY' }]);
    expect(asked.filter((a) => a.includes('/spotify/'))).toEqual([]);
  });

  it('pauses a podcast with the speaker’s own key, and plays it again', async () => {
    const episode = {
      source: 'UPNP',
      station: 'De Ochtend',
      track: 'Kerst',
      podcast: { feed: 'https://pod.example/feed', episode: 'e2' },
    };
    now = { ...episode, playStatus: 'PLAY_STATE' };
    await send({ widgetAction: 'WIDGET_ADDED' });
    await send({ clickAction: 'BUTTON' }, SMALL);
    expect(sent).toEqual([{ key: 'PAUSE' }]);
    now = { ...episode, playStatus: 'PAUSE_STATE' };
    await send({ widgetAction: 'WIDGET_UPDATE' });
    await send({ clickAction: 'BUTTON' }, SMALL);
    expect(sent).toEqual([{ key: 'PAUSE' }, { key: 'PLAY' }]);
    expect(asked.filter((a) => a.includes('/spotify/') || a.endsWith('/stop'))).toEqual([]);
  });

  it('asks a speaker again at a tap on retry, and says so meanwhile', async () => {
    await send({ widgetAction: 'WIDGET_ADDED' });
    away = true;
    await send({ widgetAction: 'WIDGET_UPDATE' });
    expect(said(last(1))).toContain('Not responding');
    away = false;
    phone.drawn = [];
    asked = [];
    await send({ clickAction: 'REFRESH' });
    expect(said(drawings(1)[0]).join(' ')).toContain('Connecting…');
    expect(asked).toContain('GET /api/devices/a/api/now');
    expect(asked.filter((a) => a.startsWith('POST'))).toEqual([]);
    expect(said(last(1))).toEqual(expect.arrayContaining(['Kitchen', 'Standby']));
    expect(said(last(1))).not.toContain('Not responding');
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

  it('sends a tap to the speaker whose presets it shows', async () => {
    // The speaker last used in the app is away: the first by name stands in.
    localStorage.setItem('soundtap.device', 'b');
    await send({ widgetAction: 'WIDGET_ADDED' });
    expect(said(last(1))).toEqual(expect.arrayContaining(['FIP', 'Kitchen']));
    // Back, and the widget has not asked again yet.
    attic = true;
    await send({ clickAction: 'PRESET', clickActionData: { index: 3 } });
    expect(asked.filter((a) => a.startsWith('POST'))).toEqual(['POST /api/devices/a/api/play/4']);
    // What came of it is asked of the speaker the widget is for now.
    expect(said(last(1))).toContain('Attic · TuneIn');
  });

  it('sends a tap to the speaker chosen for it, whatever stood in for the usual one', async () => {
    // Kitchen stands in for the Attic, and its view is kept as the usual speaker's.
    localStorage.setItem('soundtap.device', 'b');
    await send({ widgetAction: 'WIDGET_ADDED' });
    attic = true;
    await chooseSpeaker(SMALL.widgetId, 'b');
    await send({ clickAction: 'PRESET', clickActionData: { index: 3 } }, SMALL);
    expect(asked.filter((a) => a.startsWith('POST'))).toEqual(['POST /api/devices/b/api/play/4']);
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

  it('draws a cover that comes large, as a podcast cover does, read at its size', async () => {
    large = true;
    await send({ widgetAction: 'WIDGET_ADDED' });
    expect(read.sizes).not.toEqual([]);
    expect(new Set(read.sizes.map((size) => JSON.stringify(size)))).toEqual(
      new Set(['{"maxWidth":168}'])
    );
    const images = elements(last(1)).filter((e) => e.type === 'image');
    expect(images.map((e) => e.props['image'])).toEqual([
      expect.stringMatching(/^data:image\/png/u),
    ]);
  });

  it('leaves the letters where the logo is a drawing, which a widget cannot show', async () => {
    drawing = true;
    await send({ widgetAction: 'WIDGET_ADDED' });
    expect(asked).toContain('GET http://logos/fip.png');
    expect(elements(last(1)).filter((e) => e.type === 'image')).toEqual([]);
    expect(said(last(1))).toContain('FI');
  });
});
