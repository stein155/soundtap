// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { Text } from 'react-native';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, renderWithI18n, screen } from '../test/render';
import { Gateway } from '../shell/Gateway.native';
import type { browse, browseStock } from './discovery';
import { useGatewayHold } from './gatewayPref';

// The phone app's start (shell/Gateway.native.tsx). The searches find nothing; only the
// speaker used last is asked, through fetch. The desktop app's: desktop/gateway.test.tsx.
// phoneIp is the phone's own address; networkChanged tells the app the network changed.
let phoneIp = '';
let networkChanged: (() => void) | undefined;
vi.mock('expo-network', () => ({
  addNetworkStateListener: (listener: () => void) => {
    networkChanged = listener;
    return { remove: () => undefined };
  },
  getIpAddressAsync: async () => Promise.resolve(phoneIp),
}));
type Handlers = Parameters<typeof browse>[0];
let handlers: Handlers | undefined;
type StockHandlers = Parameters<typeof browseStock>[0];
let stockHandlers: StockHandlers | undefined;
vi.mock('./discovery', () => ({
  browse: (h: Handlers) => {
    handlers = h;
    return () => undefined;
  },
  browseStock: (h: StockHandlers) => {
    stockHandlers = h;
    return () => undefined;
  },
  scanNetwork: async () => Promise.resolve(),
}));
vi.mock('./install', () => ({ InstallWizard: () => null }));
vi.mock('../pages/SetupPage', () => ({ SetupPage: () => <Text>choose Wi-Fi</Text> }));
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
  phoneIp = '';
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

  // A speaker that got another address from the router (an IP change): the skeleton stays
  // while the search looks for it, and the search never flashes by.
  it('on the home skeleton while the speaker used last is looked for again', async () => {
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
    await act(async () => Promise.resolve());
    expect(screen.getByText('Recently played')).toBeInTheDocument();
    expect(screen.queryByText('Your speakers')).not.toBeInTheDocument();
    act(() =>
      handlers?.onFound({
        service: 'a',
        id: 'a',
        name: 'a',
        model: '',
        ip: '192.168.1.33',
        port: 80,
      })
    );
    expect(await screen.findByText('home')).toBeInTheDocument();
    expect(localStorage.getItem('soundtap.gateway')).toBe('http://192.168.1.33');
  });

  it('on the search once no speaker answers in time, the one used last too', async () => {
    vi.useFakeTimers();
    answering(async () => new Response('', { status: 503 }));
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    await act(async () => vi.advanceTimersByTimeAsync(1000));
    expect(screen.getByText('Recently played')).toBeInTheDocument();
    await act(async () => vi.advanceTimersByTimeAsync(5000));
    expect(screen.getByText('Your speakers')).toBeInTheDocument();
    expect(screen.getByText(KEPT)).toBeInTheDocument();
  });

  it('on the page that says so at once when the network is refused', async () => {
    vi.useFakeTimers();
    answering(async () => new Response('', { status: 503 }));
    localStorage.setItem('soundtap.gateway', KEPT);
    start();
    act(() => handlers?.onAccess?.('denied'));
    await act(async () => vi.advanceTimersByTimeAsync(100));
    expect(screen.getByText('denied')).toBeInTheDocument();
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

// The install wizard ends on the speaker's own setup network when it has no Wi-Fi yet: the app
// opens on choosing one there, as the wizard says, and does not keep that address.
describe('a speaker on its own setup network', () => {
  const SETUP = 'http://192.168.42.1';

  it('opens on choosing its Wi-Fi', async () => {
    answering(async () => new Response('{"api":1}'));
    start();
    act(() =>
      handlers?.onFound({
        service: 'a',
        id: 'a',
        name: 'a',
        model: '',
        ip: '192.168.42.1',
        port: 80,
      })
    );
    expect(await screen.findByText('choose Wi-Fi')).toBeInTheDocument();
    expect(screen.queryByText('home')).not.toBeInTheDocument();
    expect(localStorage.getItem('soundtap.gateway')).not.toBe(SETUP);
  });

  // The owner adds a speaker through setup mode while the speakers they have are away.
  it('keeps the speaker used last and its rooms', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) =>
        Promise.resolve(
          url.startsWith(KEPT) ? new Response('', { status: 503 }) : new Response('{"api":1}')
        )
      )
    );
    localStorage.setItem('soundtap.gateway', KEPT);
    localStorage.setItem('soundtap.rooms', '[]');
    start();
    act(() =>
      handlers?.onFound({
        service: 'a',
        id: 'a',
        name: 'a',
        model: '',
        ip: '192.168.42.1',
        port: 80,
      })
    );
    expect(await screen.findByText('choose Wi-Fi')).toBeInTheDocument();
    expect(localStorage.getItem('soundtap.gateway')).toBe(KEPT);
    expect(localStorage.getItem('soundtap.rooms')).toBe('[]');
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

// The app's own search reads each speaker's model itself.
describe('a speaker with Bose software', () => {
  const info = (id: string, type: string, moduleType: string) =>
    `<info deviceID="${id}"><name>${type}</name><type>${type}</type><moduleType>${moduleType}</moduleType></info>`;

  it('is offered with a note on an untested model, and not at all on a preview', async () => {
    const speakers = new Map([
      ['192.0.2.30', info('A0F6FD000030', 'SoundTouch 30', 'sm2')],
      ['192.0.2.10', info('A0F6FD000010', 'SoundTouch 10', 'sm2')],
      ['192.0.2.40', info('A0F6FD000040', 'SoundTouch Portable', 'sm2')],
    ]);
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        const { hostname } = new URL(url);
        return new Response(speakers.get(hostname) ?? '', {
          status: speakers.has(hostname) ? 200 : 404,
        });
      })
    );
    start();
    await act(async () => {
      for (const ip of speakers.keys()) stockHandlers?.onFound({ service: ip, ip });
      await Promise.resolve();
    });
    expect(await screen.findByLabelText('Install SoundTouch 30')).toBeInTheDocument();
    expect(await screen.findByLabelText('Install SoundTouch 10')).toBeInTheDocument();
    expect(screen.queryByText('SoundTouch Portable')).toBeNull();
    expect(screen.getAllByText('Not tested on this model yet')).toHaveLength(1);
  });
});

// Add speaker's install wizard sends the phone to the speaker's own network on its way: the
// app must not go back to the search then, which would close the wizard and the install.
describe('an install wizard open in the app', () => {
  function Wizard() {
    useGatewayHold();
    return <Text>wizard</Text>;
  }

  it('stays open when the phone joins the speaker’s network', async () => {
    answering(async () => new Response('{"api":1}'));
    localStorage.setItem('soundtap.gateway', KEPT);
    phoneIp = '192.168.1.20';
    renderWithI18n(
      <Gateway>
        <Wizard />
      </Gateway>
    );
    expect(await screen.findByText('wizard')).toBeInTheDocument();
    // The first check on the kept speaker is done, so the next one is not skipped as running.
    await act(async () => {
      await new Promise<void>((r) => {
        setTimeout(r, 50);
      });
    });
    phoneIp = '192.0.2.5';
    answering(async () => Promise.reject(new TypeError('unreachable')));
    await act(async () => {
      networkChanged?.();
      await new Promise<void>((r) => {
        setTimeout(r, 50);
      });
    });
    expect(screen.getByText('wizard')).toBeInTheDocument();
    expect(screen.queryByText('Your speakers')).not.toBeInTheDocument();
  });
});
