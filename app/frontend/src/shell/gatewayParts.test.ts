// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stillThere } from './gatewayParts';

// The speaker in use answers /api/version while `up` holds.
let up = true;
const fetchMock = vi.fn(async () =>
  up ? new Response('{"api":1}') : new Response('', { status: 503 })
);
beforeEach(() => {
  up = true;
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

// The device's own address, one reading per check.
const readings =
  (...ips: string[]) =>
  async () =>
    ips.shift() ?? '';

describe('stillThere', () => {
  it('keeps a speaker that answers, on the same network', async () => {
    const restart = vi.fn();
    const watch = stillThere('http://kitchen', restart, readings('10.0.0.5', '10.0.0.5'));
    await watch.check();
    await watch.check();
    expect(restart).not.toHaveBeenCalled();
    expect(fetchMock).toHaveBeenCalledWith('http://kitchen/api/version', expect.anything());
  });

  it('restarts when the speaker stops answering', async () => {
    const restart = vi.fn();
    const watch = stillThere('http://kitchen', restart);
    up = false;
    await watch.check();
    expect(restart).toHaveBeenCalledOnce();
  });

  it('restarts on a move to another network, even while the speaker answers', async () => {
    const restart = vi.fn();
    const watch = stillThere('http://kitchen', restart, readings('10.0.0.5', '192.168.1.7'));
    await watch.check();
    expect(restart).not.toHaveBeenCalled();
    await watch.check();
    expect(restart).toHaveBeenCalledOnce();
  });

  it('takes no address as no reading, so it neither moves nor forgets', async () => {
    const restart = vi.fn();
    const watch = stillThere(
      null,
      restart,
      readings('10.0.0.5', '', '10.0.0.5', '', '192.168.1.7')
    );
    await watch.check();
    await watch.check();
    await watch.check();
    await watch.check();
    expect(restart).not.toHaveBeenCalled();
    await watch.check();
    expect(restart).toHaveBeenCalledOnce();
  });

  it('takes a failed reading as no reading', async () => {
    const restart = vi.fn();
    const address = vi
      .fn<() => Promise<string>>()
      .mockResolvedValueOnce('10.0.0.5')
      .mockRejectedValueOnce(new Error('no network'))
      .mockResolvedValueOnce('10.0.0.5');
    const watch = stillThere(null, restart, address);
    await watch.check();
    await watch.check();
    await watch.check();
    expect(restart).not.toHaveBeenCalled();
  });

  it('asks nothing while searching, with no speaker in use', async () => {
    const restart = vi.fn();
    const watch = stillThere(null, restart);
    await watch.check();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(restart).not.toHaveBeenCalled();
  });

  it('asks one question at a time', async () => {
    let answer: (r: Response) => void = () => undefined;
    fetchMock.mockImplementationOnce(
      async () =>
        new Promise<Response>((r) => {
          answer = r;
        })
    );
    const restart = vi.fn();
    const watch = stillThere('http://kitchen', restart);
    const first = watch.check();
    await watch.check();
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledOnce());
    answer(new Response('', { status: 503 }));
    await first;
    expect(restart).toHaveBeenCalledOnce();
    await watch.check();
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('never restarts once stopped', async () => {
    let answer: (r: Response) => void = () => undefined;
    fetchMock.mockImplementationOnce(
      async () =>
        new Promise<Response>((r) => {
          answer = r;
        })
    );
    const restart = vi.fn();
    const watch = stillThere('http://kitchen', restart);
    const pending = watch.check();
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledOnce());
    watch.stop();
    answer(new Response('', { status: 503 }));
    await pending;
    expect(restart).not.toHaveBeenCalled();
  });

  it('stops before asking once stopped during the address reading', async () => {
    let read: (ip: string) => void = () => undefined;
    const restart = vi.fn();
    const watch = stillThere(
      'http://kitchen',
      restart,
      async () =>
        new Promise<string>((r) => {
          read = r;
        })
    );
    const pending = watch.check();
    watch.stop();
    read('10.0.0.5');
    await pending;
    expect(fetchMock).not.toHaveBeenCalled();
    expect(restart).not.toHaveBeenCalled();
  });
});
