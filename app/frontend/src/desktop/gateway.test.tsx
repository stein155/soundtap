// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// The desktop app's way in (shell/Gateway.desktop.tsx) asks the speaker in use whether it is
// still there only while the window is visible: a hidden window asks nothing, and showing it
// asks at once.
import { act, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { writePref } from '../lib/storage';
import { Gateway } from '../shell/Gateway.desktop';

// Vitest resolves modules as the web page does; the desktop app has its own way to a speaker.
vi.mock('../lib/origin', async () => import('../lib/origin.desktop'));

const fetchMock = vi.fn(async () => new Response('{"api":1}'));
let state: DocumentVisibilityState = 'visible';

beforeEach(() => {
  state = 'visible';
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state });
  writePref('soundtap.gateway', 'http://kitchen');
});
afterEach(() => vi.unstubAllGlobals());

// Each question to the speaker is one fetch of its /api/version.
const asked = () => fetchMock.mock.calls.length;
// Long enough for a check that did start to reach its fetch.
const settle = async () =>
  act(async () => {
    await new Promise((r) => {
      setTimeout(r, 50);
    });
  });

describe('desktop gateway', () => {
  it('asks the speaker in use only while the window is visible', async () => {
    render(
      <Gateway>
        <p>app</p>
      </Gateway>
    );
    await screen.findByText('app');
    await settle();
    const before = asked();
    expect(fetchMock).toHaveBeenLastCalledWith('http://kitchen/api/version', expect.anything());

    state = 'hidden';
    document.dispatchEvent(new Event('visibilitychange'));
    window.dispatchEvent(new Event('online'));
    await settle();
    expect(asked()).toBe(before);

    state = 'visible';
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(asked()).toBe(before + 1);
  });
});
