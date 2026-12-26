// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Text } from 'react-native';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, renderWithI18n, screen, waitFor } from '../test/render';
import { Gateway } from '../shell/Gateway.desktop';

// The desktop app's start (shell/Gateway.desktop.tsx). The search never ends unless a test says
// so; only the speaker used last is asked, through fetch. The phone app's:
// native/gateway.test.tsx.
const invoke = vi.hoisted(() => vi.fn(async () => new Promise(vi.fn())));
vi.mock('@tauri-apps/api/core', () => ({ invoke }));
// The desktop's twin of the gateway's origin, as its build picks it.
vi.mock('../lib/origin', async () => import('../lib/origin.desktop'));
vi.mock('../pages/SetupPage', () => ({ SetupPage: () => <Text>choose Wi-Fi</Text> }));

const KEPT = 'http://kitchen';
const answering = (answer: () => Promise<Response>) => vi.stubGlobal('fetch', vi.fn(answer));
const never = async () => new Promise<Response>(vi.fn());
const home = <Text>home</Text>;
const start = () => renderWithI18n(<Gateway>{home}</Gateway>);

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe('the desktop app starts', () => {
  it('on the home skeleton, not the search, once set up', () => {
    answering(never);
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    expect(screen.getByText('Recently played')).toBeInTheDocument();
    expect(screen.queryByText('Your speakers')).not.toBeInTheDocument();
  });

  it('on the search when not set up yet', () => {
    answering(never);
    start();
    expect(screen.getByText('Your speakers')).toBeInTheDocument();
    expect(screen.queryByText('Recently played')).not.toBeInTheDocument();
  });

  // A speaker that got another address from the router (an IP change): the skeleton stays
  // while the network search looks for it, and the search never flashes by.
  it('on the home skeleton while the speaker used last is looked for again', async () => {
    let found: (list: { ip: string; port: number }[]) => void = () => undefined;
    invoke.mockReturnValueOnce(
      new Promise((resolve) => {
        found = resolve;
      })
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) =>
        Promise.resolve(
          url.startsWith(KEPT) ? new Response('', { status: 503 }) : new Response('{"api":1}')
        )
      )
    );
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    await waitFor(() => expect(invoke).toHaveBeenCalled());
    expect(screen.getByText('Recently played')).toBeInTheDocument();
    expect(screen.queryByText('Your speakers')).not.toBeInTheDocument();
    act(() => found([{ ip: '192.168.1.33', port: 80 }]));
    expect(await screen.findByText('home')).toBeInTheDocument();
    expect(localStorage.getItem('soundtap.gateway')).toBe('http://192.168.1.33');
  });

  it('on the search once no speaker answers, the one used last too', async () => {
    answering(async () => new Response('', { status: 503 }));
    invoke.mockResolvedValueOnce([]);
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    expect(await screen.findByText('Search again')).toBeInTheDocument();
    expect(screen.getByText('Your speakers')).toBeInTheDocument();
    expect(screen.getByText(KEPT)).toBeInTheDocument();
  });

  it('on the home page once the speaker used last answers', async () => {
    answering(async () => new Response('{"api":1}'));
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    expect(await screen.findByText('home')).toBeInTheDocument();
  });

  it('on the search, not the skeleton, when the owner searches again', async () => {
    vi.stubGlobal('fetch', vi.fn(never).mockResolvedValueOnce(new Response('', { status: 503 })));
    invoke.mockResolvedValueOnce([]);
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    fireEvent.click(await screen.findByText('Search again'));
    expect(screen.getByText('Your speakers')).toBeInTheDocument();
    expect(screen.queryByText('Recently played')).not.toBeInTheDocument();
  });
});

// Started before the network was there (a laptop that wakes up), the search finds nothing.
describe('the desktop app that found no speaker', () => {
  const lateAnswer = () => {
    const fetchMock = vi.fn(async () => Promise.resolve(new Response('{"api":1}')));
    vi.stubGlobal('fetch', fetchMock.mockResolvedValueOnce(new Response('', { status: 503 })));
    invoke.mockResolvedValueOnce([]);
    localStorage.setItem('soundtap.gateway', KEPT);
  };

  it('searches again by itself when the network comes back', async () => {
    const listens = vi.spyOn(window, 'addEventListener');
    lateAnswer();
    start();
    await screen.findByText('Search again');
    // The page that says "Search again" listens for the network only once its effects ran,
    // which can be after it is drawn: an event before that went unheard (CI, 2026-12-25).
    try {
      await waitFor(() => {
        expect(listens).toHaveBeenCalledWith('online', expect.any(Function));
      });
    } finally {
      listens.mockRestore();
    }
    act(() => {
      window.dispatchEvent(new Event('online'));
    });
    expect(await screen.findByText('home')).toBeInTheDocument();
  });

  it('asks the speaker used last again now and then', async () => {
    vi.useFakeTimers();
    try {
      lateAnswer();
      start();
      await act(async () => vi.advanceTimersByTimeAsync(100));
      expect(screen.getByText('Search again')).toBeInTheDocument();
      await act(async () => vi.advanceTimersByTimeAsync(15_000));
      expect(screen.getByText('home')).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it('shows the search, not Search again, after a look at the address page', async () => {
    vi.stubGlobal('fetch', vi.fn(never).mockResolvedValueOnce(new Response('', { status: 503 })));
    invoke.mockResolvedValueOnce([]);
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    await screen.findByText('Search again');
    fireEvent.click(screen.getByText('Enter the address yourself'));
    fireEvent.click(screen.getByLabelText('Back'));
    expect(screen.getByText('Searching your Wi-Fi network…')).toBeInTheDocument();
    expect(screen.queryByText('Search again')).not.toBeInTheDocument();
  });

  it('leaves the app alone once the speaker is back', async () => {
    vi.useFakeTimers();
    try {
      lateAnswer();
      start();
      await act(async () => vi.advanceTimersByTimeAsync(100));
      await act(async () => vi.advanceTimersByTimeAsync(15_000));
      const shown = screen.getByText('home');
      await act(async () => {
        window.dispatchEvent(new Event('online'));
        await vi.advanceTimersByTimeAsync(100);
      });
      // The same page still, not one drawn again after a new search.
      expect(screen.getByText('home')).toBe(shown);
    } finally {
      vi.useRealTimers();
    }
  });
});

// Once in use, the app asks its speaker whether it is still there only while the window is
// visible: a hidden window asks nothing, and showing it asks at once.
describe('the desktop app in use', () => {
  const fetchMock = vi.fn(async () => new Response('{"api":1}'));
  let state: DocumentVisibilityState = 'visible';

  beforeEach(() => {
    state = 'visible';
    fetchMock.mockClear();
    vi.stubGlobal('fetch', fetchMock);
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state });
    localStorage.setItem('soundtap.gateway', KEPT);
  });
  afterEach(() => Reflect.deleteProperty(document, 'visibilityState'));

  // Each question to the speaker is one fetch of its /api/version.
  const asked = () => fetchMock.mock.calls.length;
  // Long enough for a check that did start to reach its fetch.
  const settle = async () =>
    act(async () => {
      await new Promise((r) => {
        setTimeout(r, 50);
      });
    });

  it('asks the speaker in use only while the window is visible', async () => {
    start();
    await screen.findByText('home');
    await settle();
    const before = asked();
    expect(fetchMock).toHaveBeenLastCalledWith(`${KEPT}/api/version`, expect.anything());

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

// A speaker without Wi-Fi yet opens its own setup network (a factory reset ends there). As on
// the phone (native/gateway.test.tsx), the app opens on choosing its Wi-Fi there, and keeps the
// speaker used last and its rooms for when the computer is back on its own network.
describe('a speaker on its own setup network', () => {
  it('opens on choosing its Wi-Fi', async () => {
    answering(async () => new Response('{"api":1}'));
    invoke.mockResolvedValueOnce([{ ip: '192.168.42.1', port: 80 }]);
    start();
    expect(await screen.findByText('choose Wi-Fi')).toBeInTheDocument();
    expect(screen.queryByText('home')).not.toBeInTheDocument();
    expect(localStorage.getItem('soundtap.gateway')).toBeNull();
  });

  it('keeps the speaker used last and its rooms', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) =>
        Promise.resolve(
          url.startsWith(KEPT) ? new Response('', { status: 503 }) : new Response('{"api":1}')
        )
      )
    );
    invoke.mockResolvedValueOnce([{ ip: '192.168.42.1', port: 80 }]);
    localStorage.setItem('soundtap.gateway', KEPT);
    localStorage.setItem('soundtap.rooms', '[]');
    start();
    expect(await screen.findByText('choose Wi-Fi')).toBeInTheDocument();
    expect(localStorage.getItem('soundtap.gateway')).toBe(KEPT);
    expect(localStorage.getItem('soundtap.rooms')).toBe('[]');
  });
});
