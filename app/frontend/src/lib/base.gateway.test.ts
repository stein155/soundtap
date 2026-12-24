// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { apiFetch, apiURL } from './base';
import { setGateway } from './origin.native';

vi.mock('./origin', async () => import('./origin.native'));

// The app's gateway on SoundTap before 0.1.0-alpha.47, on a board that cannot read its serial
// (a SoundTouch 300): it lists itself by its MAC and does not answer to it.
const BAR = 'A0B1C2D3E4F5';
let asked: string[] = [];

function answer(path: string): Response {
  if (path === '/api/devices') {
    return Response.json({
      devices: [
        { id: BAR, name: 'Living room', self: true },
        { id: 'KITCHEN', name: 'Kitchen', self: false },
      ],
    });
  }
  if (path.startsWith(`/api/devices/${BAR}/`) || path.startsWith('/api/devices/GONE/')) {
    return Response.json({ error: 'unknown device', code: 'not_found' }, { status: 404 });
  }
  if (path.endsWith('/api/scenes')) return new Response('404 page not found', { status: 404 });
  return Response.json({ path });
}

beforeEach(() => {
  asked = [];
  setGateway('http://other');
  setGateway('http://bar');
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    asked.push(`${init?.method ?? 'GET'} ${url.replace('http://bar', '')}`);
    return Promise.resolve(answer(new URL(url).pathname));
  });
});

describe('a gateway that does not answer to its own id', () => {
  it('is asked without the id, from the first refusal on', async () => {
    const now = await apiFetch(apiURL('/api/now', BAR));
    expect(await now.json()).toEqual({ path: '/api/now' });
    expect(asked).toEqual([`GET /api/devices/${BAR}/api/now`, 'GET /api/devices', 'GET /api/now']);
    await apiFetch(apiURL('/api/core-update', BAR), { method: 'POST' });
    expect(asked.slice(3)).toEqual(['POST /api/core-update']);
  });

  it('still reaches the other speakers through it by their ids', async () => {
    await apiFetch(apiURL('/api/now', BAR));
    const other = await apiFetch(apiURL('/api/now', 'KITCHEN'));
    expect(await other.json()).toEqual({ path: '/api/devices/KITCHEN/api/now' });
  });

  it('is not asked for a speaker it does not know', async () => {
    const gone = await apiFetch(apiURL('/api/play/1', 'GONE'), { method: 'POST' });
    expect(gone.status).toBe(404);
    expect(await gone.json()).toEqual({ error: 'unknown device', code: 'not_found' });
    // Its list is read once to see that the id is not its own, not on every refusal.
    await apiFetch(apiURL('/api/play/1', 'GONE'), { method: 'POST' });
    expect(asked).toEqual([
      'POST /api/devices/GONE/api/play/1',
      'GET /api/devices',
      'POST /api/devices/GONE/api/play/1',
    ]);
  });

  it('keeps the id on a speaker that only lacks a route', async () => {
    const scenes = await apiFetch(apiURL('/api/scenes', 'KITCHEN'));
    expect(scenes.status).toBe(404);
    expect(asked).toEqual(['GET /api/devices/KITCHEN/api/scenes']);
  });

  it('is asked by its id again once the app is on another gateway', async () => {
    await apiFetch(apiURL('/api/now', BAR));
    setGateway('http://attic');
    asked = [];
    await apiFetch(apiURL('/api/volume', BAR));
    expect(asked).toEqual([`GET http://attic/api/devices/${BAR}/api/volume`]);
  });
});
