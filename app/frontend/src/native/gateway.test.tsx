// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Text } from 'react-native';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, renderWithI18n, screen } from '../test/render';
import { Gateway } from '../shell/Gateway.native';
import type { browse } from './discovery';

// The phone app's start (shell/Gateway.native.tsx). The searches find nothing; only the
// speaker used last is asked, through fetch. The desktop app's: desktop/gateway.test.tsx.
vi.mock('expo-network', () => ({
  addNetworkStateListener: () => ({ remove: () => undefined }),
  getIpAddressAsync: async () => Promise.resolve(''),
}));
type Handlers = Parameters<typeof browse>[0];
let handlers: Handlers | undefined;
vi.mock('./discovery', () => ({
  browse: (h: Handlers) => {
    handlers = h;
    return () => undefined;
  },
  browseStock: () => () => undefined,
  scanNetwork: async () => Promise.resolve(),
}));
vi.mock('./install', () => ({ InstallWizard: () => null }));
// The welcome pages draw with react-native-svg, which the web's test run cannot load.
vi.mock('./FirstStart', () => ({
  Denied: () => <Text>denied</Text>,
  Permission: ({ waiting, onNext }: { readonly waiting: boolean; readonly onNext: () => void }) => (
    <Text onPress={onNext}>{waiting ? 'waiting' : 'permission'}</Text>
  ),
  Welcome: ({ onNext }: { readonly onNext: () => void }) => <Text onPress={onNext}>welcome</Text>,
}));
// The app's twin of the gateway's origin, as Metro picks it.
vi.mock('../lib/origin', async () => import('../lib/origin.native'));

const KEPT = 'http://kitchen';
const answering = (answer: () => Promise<Response>) => vi.stubGlobal('fetch', vi.fn(answer));
const never = async () => new Promise<Response>(vi.fn());
const home = <Text>home</Text>;
const start = () => renderWithI18n(<Gateway>{home}</Gateway>);

beforeEach(() => {
  localStorage.clear();
  // Past the welcome, which the very first start shows before the search.
  localStorage.setItem('soundtap.welcomed', '1');
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('the phone app starts', () => {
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

  it('on the search once the speaker used last does not answer', async () => {
    answering(async () => new Response('', { status: 503 }));
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    expect(await screen.findByText('Your speakers')).toBeInTheDocument();
    expect(screen.getByText(KEPT)).toBeInTheDocument();
  });

  it('on the home page once the speaker used last answers', async () => {
    answering(async () => new Response('{"api":1}'));
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    expect(await screen.findByText('home')).toBeInTheDocument();
  });

  it('on the search, not the skeleton, when the owner searches again', async () => {
    vi.useFakeTimers();
    const fetch = vi.fn(never).mockResolvedValueOnce(new Response('', { status: 503 }));
    vi.stubGlobal('fetch', fetch);
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    // The search gives up after a while; Search again starts it anew.
    await act(async () => vi.advanceTimersByTimeAsync(6000));
    fireEvent.click(screen.getByText('Search again'));
    expect(screen.getByText('Your speakers')).toBeInTheDocument();
    expect(screen.queryByText('Recently played')).not.toBeInTheDocument();
  });
});

describe('the very first start', () => {
  const ask = () => {
    vi.useFakeTimers();
    localStorage.clear();
    start();
    fireEvent.click(screen.getByText('welcome'));
    fireEvent.click(screen.getByText('permission'));
  };
  const wait = async (ms: number) => act(async () => vi.advanceTimersByTimeAsync(ms));

  it('goes from the permission straight to the home page', async () => {
    answering(async () => new Response('{"api":1}'));
    ask();
    // However long the system's question stays open.
    await wait(10000);
    expect(screen.getByText('waiting')).toBeInTheDocument();
    act(() => handlers?.onAccess?.('granted'));
    await wait(500);
    expect(screen.queryByText('Your speakers')).not.toBeInTheDocument();
    act(() =>
      handlers?.onFound({ service: 'a', id: 'a', name: 'a', model: '', ip: '192.0.2.1', port: 80 })
    );
    await wait(0);
    expect(screen.getByText('home')).toBeInTheDocument();
  });

  it('shows the search when no speaker answers in time', async () => {
    answering(never);
    ask();
    act(() => handlers?.onAccess?.('granted'));
    await wait(2000);
    expect(screen.getByText('Your speakers')).toBeInTheDocument();
  });

  it('says so at once when the network is refused', () => {
    answering(never);
    ask();
    act(() => handlers?.onAccess?.('denied'));
    expect(screen.getByText('denied')).toBeInTheDocument();
  });
});
