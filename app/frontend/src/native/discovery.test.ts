// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeEach, describe, expect, it, vi } from 'vitest';

// A browser that records what discovery asks of it and lets a test answer by hand.
const h = vi.hoisted(() => {
  type Fn = (...a: unknown[]) => void;
  const state = {
    browsers: [] as FakeZeroconf[],
    construct: null as null | (() => void),
    access: null as null | Promise<string>,
  };
  class FakeZeroconf {
    public handlers = new Map<string, Fn>();
    public scans: unknown[] = [];
    public stops = 0;
    public cleared = 0;
    private readonly access = state.access;
    public constructor() {
      state.construct?.();
      state.browsers.push(this);
    }
    public on(event: string, fn: Fn) {
      this.handlers.set(event, fn);
    }
    public emit(event: string, ...args: unknown[]) {
      this.handlers.get(event)?.(...args);
    }
    public async checkLocalNetworkAccess(): Promise<string> {
      return this.access ?? 'granted';
    }
    public scan(options: unknown) {
      this.scans.push(options);
    }
    public stop() {
      this.stops += 1;
    }
    public removeDeviceListeners() {
      this.cleared += 1;
    }
  }
  return { state, FakeZeroconf };
});

vi.mock('react-native-zeroconf', () => ({ default: h.FakeZeroconf }));
vi.mock('expo-network', () => ({ getIpAddressAsync: vi.fn() }));
vi.mock('../lib/install/stock', () => ({ stockInfo: vi.fn() }));

import { browse, browseStock, scanNetwork, type FoundSpeaker } from './discovery';
import { getIpAddressAsync } from 'expo-network';
import { stockInfo } from '../lib/install/stock';

const settle = async () =>
  new Promise((r) => {
    setTimeout(r, 0);
  });
// The browser a browse made: the first, or counted from the end.
const browser = (i = 0) => {
  const zc = h.state.browsers.at(i);
  if (!zc) throw new Error(`no browser ${i}`);
  return zc;
};
// The address of the first speaker a handler was told of.
const firstIp = (onFound: { mock: { calls: [FoundSpeaker][] } }) => onFound.mock.calls[0]?.[0].ip;
const service = (over: Record<string, unknown> = {}) => ({
  name: 'kitchen',
  port: 80,
  ipv4: ['192.168.1.20'],
  addresses: ['192.168.1.20'],
  txt: { id: 'abc', name: 'Kitchen', model: 'ST10' },
  ...over,
});

beforeEach(() => {
  h.state.browsers.length = 0;
  h.state.construct = null;
  h.state.access = null;
});

describe('browse', () => {
  it('waits for the permission answer before it scans', async () => {
    let answer!: (a: string) => void;
    h.state.access = new Promise((r) => {
      answer = r;
    });
    const onAccess = vi.fn();
    browse({ onFound: vi.fn(), onLost: vi.fn(), onAccess });
    const zc = browser();
    await settle();
    expect(zc.scans).toEqual([]);
    answer('granted');
    await settle();
    expect(onAccess).toHaveBeenCalledWith('granted');
    expect(zc.scans).toEqual([{ type: 'soundtap', protocol: 'tcp', domain: 'local.' }]);
  });

  it('reports a refusal to the owner', async () => {
    h.state.access = Promise.resolve('denied');
    const onAccess = vi.fn();
    browse({ onFound: vi.fn(), onLost: vi.fn(), onAccess });
    await settle();
    expect(onAccess).toHaveBeenCalledWith('denied');
    expect(browser().scans).toEqual([]);
  });

  it('treats a failed permission check as unknown and still scans', async () => {
    h.state.access = Promise.reject(new Error('boom'));
    const onAccess = vi.fn();
    browse({ onFound: vi.fn(), onLost: vi.fn(), onAccess });
    await settle();
    expect(onAccess).toHaveBeenCalledWith('unknown');
    expect(browser().scans).toHaveLength(1);
  });

  it('stops, drops its listeners and ignores a late answer after cleanup', async () => {
    let answer!: (a: string) => void;
    h.state.access = new Promise((r) => {
      answer = r;
    });
    const onAccess = vi.fn();
    const stop = browse({ onFound: vi.fn(), onLost: vi.fn(), onAccess });
    const zc = browser();
    stop();
    answer('granted');
    await settle();
    expect(zc.stops).toBe(1);
    expect(zc.cleared).toBe(1);
    expect(onAccess).not.toHaveBeenCalled();
    expect(zc.scans).toEqual([]);
  });

  it('does nothing when the native module is missing', () => {
    h.state.construct = () => {
      throw new Error('no native module');
    };
    const onFound = vi.fn();
    const stop = browse({ onFound, onLost: vi.fn() });
    expect(h.state.browsers).toEqual([]);
    expect(() => stop()).not.toThrow();
  });

  it('passes every announcement on, so a repeated one reaches the caller each time', async () => {
    const found: FoundSpeaker[] = [];
    const onLost = vi.fn();
    browse({ onFound: (s) => found.push(s), onLost });
    const zc = browser();
    zc.emit('resolved', service());
    zc.emit('resolved', service());
    zc.emit('resolved', service({ ipv4: ['192.168.1.21'], addresses: ['192.168.1.21'] }));
    zc.emit('remove', 'kitchen');
    expect(found.map((s) => s.ip)).toEqual(['192.168.1.20', '192.168.1.20', '192.168.1.21']);
    expect(found[0]).toEqual({
      service: 'kitchen',
      ip: '192.168.1.20',
      port: 80,
      id: 'abc',
      name: 'Kitchen',
      model: 'ST10',
    });
    expect(onLost).toHaveBeenCalledWith('kitchen');
  });

  it('survives a resolve error and skips an announcement without address or port', () => {
    const onFound = vi.fn();
    browse({ onFound, onLost: vi.fn() });
    const zc = browser();
    expect(() => zc.emit('error', new Error('resolve failed'))).not.toThrow();
    zc.emit('resolved', service({ ipv4: [], addresses: ['fe80::1'] }));
    zc.emit('resolved', service({ port: 0 }));
    expect(onFound).not.toHaveBeenCalled();
  });
});

describe('advertised address and port', () => {
  const heard = (over: Record<string, unknown>) => {
    const onFound = vi.fn<(s: FoundSpeaker) => void>();
    browse({ onFound, onLost: vi.fn() });
    browser(-1).emit('resolved', service(over));
    return onFound;
  };

  it('skips an address in the IPv4 list that is no usable IPv4 address', () => {
    const onFound = heard({ ipv4: ['999.1.1.1', '192.168.1.30'], addresses: [] });
    expect(firstIp(onFound)).toBe('192.168.1.30');
  });

  it('falls back to the plain address list only for a valid address', () => {
    expect(firstIp(heard({ ipv4: [], addresses: ['1.2.3.999', '10.0.0.7'] }))).toBe('10.0.0.7');
    expect(heard({ ipv4: [], addresses: ['1.2.3.999', 'fe80::1'] })).not.toHaveBeenCalled();
  });

  it('refuses an octet with a leading zero, for both service types', () => {
    for (const ip of ['010.0.0.1', '192.168.01.5', '192.168.1.007', '00.1.1.1']) {
      expect(heard({ ipv4: [ip], addresses: [ip] })).not.toHaveBeenCalled();
    }
    // A padded address does not hide a good one behind it.
    const onFound = heard({ ipv4: ['192.168.001.9'], addresses: ['192.168.1.9'] });
    expect(firstIp(onFound)).toBe('192.168.1.9');
    const stock = vi.fn();
    browseStock({ onFound: stock, onLost: vi.fn() });
    browser(-1).emit('resolved', service({ ipv4: ['10.0.0.09'], addresses: [] }));
    expect(stock).not.toHaveBeenCalled();
    browser(-1).emit('resolved', service({ ipv4: ['10.0.0.09', '10.0.0.9'] }));
    expect(stock).toHaveBeenCalledWith({ service: 'kitchen', ip: '10.0.0.9' });
  });

  it('refuses addresses outside private, link-local and the setup address', () => {
    for (const ip of [
      '127.0.0.1',
      '0.0.0.0',
      '224.0.0.251',
      '8.8.8.8',
      '100.64.0.1',
      '172.32.0.1',
      '192.0.2.2',
    ]) {
      expect(heard({ ipv4: [ip], addresses: [ip] })).not.toHaveBeenCalled();
    }
  });

  it('accepts every address of the scope, and filters before it chooses', () => {
    for (const ip of [
      '10.1.2.3',
      '172.16.0.1',
      '172.31.0.1',
      '192.168.0.1',
      '169.254.1.2',
      '192.0.2.1',
    ]) {
      expect(firstIp(heard({ ipv4: [ip], addresses: [] }))).toBe(ip);
    }
    // A public address first, in either list, does not hide the one behind it.
    const onFound = heard({ ipv4: ['8.8.8.8'], addresses: ['8.8.4.4', '10.0.0.7'] });
    expect(firstIp(onFound)).toBe('10.0.0.7');
    const stock = vi.fn();
    browseStock({ onFound: stock, onLost: vi.fn() });
    browser(-1).emit('resolved', service({ ipv4: ['8.8.8.8', '192.168.1.4'] }));
    expect(stock).toHaveBeenCalledWith({ service: 'kitchen', ip: '192.168.1.4' });
  });

  it('refuses a port that is no port', () => {
    for (const port of [0, -1, 65536, 80.5, Number.NaN, '80']) {
      expect(heard({ port })).not.toHaveBeenCalled();
    }
    expect(heard({ port: 65535 })).toHaveBeenCalled();
  });

  it('uses the same choice for a Bose speaker', () => {
    const onFound = vi.fn();
    browseStock({ onFound, onLost: vi.fn() });
    browser().emit('resolved', service({ ipv4: ['999.1.1.1'], addresses: ['10.0.0.9'] }));
    expect(onFound).toHaveBeenCalledWith({ service: 'kitchen', ip: '10.0.0.9' });
  });
});

describe('browseStock', () => {
  it('scans for the Bose type and reports the address', async () => {
    const onFound = vi.fn();
    const stop = browseStock({ onFound, onLost: vi.fn() });
    const zc = browser();
    await settle();
    expect(zc.scans).toEqual([{ type: 'soundtouch', protocol: 'tcp', domain: 'local.' }]);
    zc.emit('resolved', service({ name: 'bose', port: 8090 }));
    expect(onFound).toHaveBeenCalledWith({ service: 'bose', ip: '192.168.1.20' });
    stop();
    expect(zc.stops).toBe(1);
  });
});

describe('scanNetwork cancellation', () => {
  it('does not probe malformed phone addresses', async () => {
    for (const address of ['192.168.001.9', '10.999.1.1', '192.168.1.256']) {
      vi.mocked(getIpAddressAsync).mockResolvedValue(address);
      const probe = vi.fn();
      vi.mocked(stockInfo).mockClear();
      // eslint-disable-next-line no-await-in-loop -- one phone address after another
      await scanNetwork(vi.fn(), probe, () => false);
      expect(probe).not.toHaveBeenCalled();
      expect(stockInfo).not.toHaveBeenCalled();
    }
  });

  it('keeps the other workers going while one host is slow', async () => {
    vi.mocked(getIpAddressAsync).mockResolvedValue('192.168.1.1');
    vi.mocked(stockInfo).mockResolvedValue(null);
    let release!: () => void;
    const slow = new Promise<void>((resolve) => {
      release = resolve;
    });
    const probe = vi.fn(async (origin: string) => {
      if (origin === 'http://192.168.1.2') await slow;
    });
    const scan = scanNetwork(vi.fn(), probe, () => false);
    await settle();
    expect(probe).toHaveBeenCalledTimes(253);
    release();
    await scan;
  });

  it('scans only a private /24 around the phone', async () => {
    for (const [address, first] of [
      ['10.1.2.3', 'http://10.1.2.1'],
      ['172.31.0.9', 'http://172.31.0.1'],
      ['169.254.1.1', undefined],
      ['192.0.2.1', undefined],
    ] as const) {
      vi.mocked(getIpAddressAsync).mockResolvedValue(address);
      vi.mocked(stockInfo).mockResolvedValue(null);
      const probe = vi.fn(async (_origin: string) => undefined);
      // eslint-disable-next-line no-await-in-loop -- one phone address after another
      await scanNetwork(vi.fn(), probe, () => false);
      expect(probe.mock.calls[0]?.[0]).toBe(first);
      expect(probe).toHaveBeenCalledTimes(first ? 253 : 0);
    }
  });

  it('does not start another host or deliver late stock results', async () => {
    vi.mocked(getIpAddressAsync).mockResolvedValue('192.168.1.1');
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    const probe = vi.fn(async () => pending);
    vi.mocked(stockInfo).mockImplementation(async () => {
      await pending;
      return { name: 'late', type: 'ST10', deviceID: 'late' };
    });
    const onFound = vi.fn();
    let stopped = false;
    const scan = scanNetwork(onFound, probe, () => stopped);
    await settle();
    const started = probe.mock.calls.length;
    expect(started).toBeGreaterThan(0);
    expect(started).toBeLessThan(253);
    stopped = true;
    release();
    await scan;
    expect(probe).toHaveBeenCalledTimes(started);
    expect(onFound).not.toHaveBeenCalled();
  });
});
