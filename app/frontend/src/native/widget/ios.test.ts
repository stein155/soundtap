// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { renderVoltraVariantToJson } from '@use-voltra/ios';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { registerWidgets } from './index.ios';
import type { Env } from './ios/parts';
import Player from './ios/player';
import Presets, { timeline } from './ios/presets';
import { tapId, tapOf, type Shown, type Tap } from './ios/shown';
import { refreshAll } from './update';

// The iPhone's widgets: what the app hands them, what they draw of it, and what a tap asks of
// the speaker. Drawn by Voltra's own renderer, up to the text it gives iOS.

const phone = vi.hoisted(() => ({
  kept: new Map<string, string>(),
  shown: new Map<string, unknown>(),
  offered: [] as unknown[],
  tap: (_: { identifier: string }): void => undefined,
}));
vi.mock('@use-voltra/ios-client', () => ({
  addVoltraListener: (_: string, listener: typeof phone.tap) => {
    phone.tap = listener;
  },
  updateDynamicWidget: async (id: string, shown: unknown) =>
    Promise.resolve(phone.shown.set(id, JSON.parse(JSON.stringify(shown)))),
  setWidgetParameterOptions: async (...given: unknown[]) =>
    Promise.resolve(phone.offered.push(given)),
  preloadImages: async () => Promise.resolve({ succeeded: [], failed: [] }),
  reloadWidgets: async () => Promise.resolve(),
}));
vi.mock('@react-native-async-storage/async-storage', () => ({
  default: {
    getItem: async (key: string) => Promise.resolve(phone.kept.get(key) ?? null),
    setItem: async (key: string, value: string) => Promise.resolve(phone.kept.set(key, value)),
    removeItem: async (key: string) => Promise.resolve(phone.kept.delete(key)),
    getAllKeys: async () => Promise.resolve([...phone.kept.keys()]),
  },
}));
vi.mock('./screen', async () => import('./screen.ios'));
vi.mock('./picture', () => ({ loadPicture: async () => Promise.resolve(null) }));
vi.mock('../../lib/origin', async () => import('../../lib/origin.native'));
vi.mock('../../lib/storage', async (web) => ({
  ...(await web<object>()),
  hydratePrefs: async () => Promise.resolve(),
}));

const FIP = { source: 'TUNEIN', station: 'FIP', stationId: 's1', playStatus: 'PLAY_STATE' };
let asked: string[] = [];
let now: Record<string, unknown> = {};

function answer(url: string, method: string): Response {
  const path = new URL(url).pathname;
  // A SoundTouch 300 does not know its own id.
  if (path.startsWith('/api/devices/a/')) return new Response('', { status: 404 });
  if (method === 'POST') {
    now = path.endsWith('/stop') ? { source: 'STANDBY', standby: true } : FIP;
    return Response.json({});
  }
  if (path === '/api/devices') {
    return Response.json({
      devices: [
        { id: 'b', name: 'Attic', model: 'SoundTouch 10', self: false },
        { id: 'a', name: 'Kitchen', model: 'SoundTouch 20', self: true },
      ],
    });
  }
  if (path.endsWith('/presets')) {
    return Response.json([{ slot: 1, name: 'Radio *1*', stationId: 's2', source: 'TUNEIN' }]);
  }
  return Response.json(path.includes('/devices/b/') ? { source: 'STANDBY' } : now);
}

const shown = () => {
  const last = phone.shown.get('presets');

  return (last ?? {}) as Shown;
};
// Every text in what Voltra hands to iOS.
function texts(node: unknown): string[] {
  if (Array.isArray(node)) return node.flatMap(texts);
  if (typeof node !== 'object' || node === null) return [];
  const { t, c } = node as { t?: unknown; c?: unknown };
  return t === 0 && typeof c === 'string' ? [c] : Object.values(node).flatMap(texts);
}
const drawn = (widget: typeof Presets, { speaker = '', at = Date.now() } = {}) => {
  // eslint-disable-next-line @typescript-eslint/no-unsafe-type-assertion -- the parts of it the widgets read
  const env = {
    // iOS hands it over as a number, whatever Voltra types it as.
    date: at,
    widgetFamily: 'systemMedium',
    colorScheme: 'light',
    configuration: { speaker },
  } as unknown as Env;
  return texts(renderVoltraVariantToJson(widget(shown(), env)));
};
const tapped = async (tap: Tap, until: string) => {
  phone.tap({ identifier: tapId(tap) });
  await vi.waitFor(() => expect(asked).toContain(until));
};

beforeEach(async () => {
  asked = [];
  now = { source: 'STANDBY', standby: true };
  localStorage.setItem('soundtap.gateway', 'http://kitchen');
  vi.stubGlobal('fetch', async (input: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    asked.push(`${method} ${input.replace('http://kitchen', '')}`);
    return Promise.resolve(answer(input, method));
  });
  registerWidgets();
  await refreshAll();
});

describe('the widgets on an iPhone', () => {
  it('are for the speaker the app is on, until another is chosen', () => {
    expect(drawn(Player)).toEqual(['Kitchen', 'Standby']);
    expect(drawn(Player, { speaker: 'b' })).toEqual(['Attic', 'Standby']);
    expect(phone.offered.at(-1)).toEqual([
      expect.any(String),
      'speaker',
      [
        { value: 'a', title: 'Kitchen' },
        { value: 'b', title: 'Attic' },
      ],
    ]);
  });

  it('show the presets, with a name as it is written', () => {
    expect(drawn(Presets)).toEqual(expect.arrayContaining(['Radio \\*1\\*', 'Empty', 'Kitchen']));
  });

  it('start a preset on a tap, and stop it again', async () => {
    await tapped({ on: 'preset', index: 0, speaker: 'a' }, 'POST /api/play/1');
    await vi.waitFor(() => expect(drawn(Player)).toContain('Kitchen · TuneIn'));
    // The other speaker's drawing is still there.
    expect(drawn(Player, { speaker: 'b' })).toEqual(['Attic', 'Standby']);
    await tapped({ on: 'button', speaker: 'a' }, 'POST /api/stop');
    await vi.waitFor(() => expect(drawn(Player)).toEqual(['Kitchen', 'Standby']));
  });

  it('ask another speaker through the one the app is on', async () => {
    await tapped({ on: 'preset', index: 0, speaker: 'b' }, 'POST /api/devices/b/api/play/1');
  });

  it('no longer say what plays half an hour after they heard it', async () => {
    now = FIP;
    await refreshAll();
    const later = Math.max(...timeline(shown()));
    expect(drawn(Player, { at: later - 1 })).toContain('FIP');
    expect(drawn(Player, { at: later })).toEqual(['Kitchen', 'SoundTouch 20']);
  });

  it('ask to open the app before that has found a speaker', async () => {
    localStorage.clear();
    asked = [];
    phone.tap({ identifier: tapId({ on: 'refresh', speaker: '' }) });
    await vi.waitFor(() => expect(drawn(Player)).toEqual(['Open SoundTap to find your speakers']));
    expect(asked).toEqual([]);
  });

  it('take only a tap of their own', () => {
    expect(tapOf(tapId({ on: 'refresh', speaker: 'a' }))).toEqual({ on: 'refresh', speaker: 'a' });
    expect(['', 'null', '{"on":"preset","speaker":"a"}', '{"on":"button"}'].map(tapOf)).toEqual([
      null,
      null,
      null,
      null,
    ]);
  });
});
