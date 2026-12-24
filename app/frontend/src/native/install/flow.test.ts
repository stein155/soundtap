// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../lib/install/stock', async (actual) => ({
  ...(await actual<typeof import('../../lib/install/stock')>()),
  runsSoundTap: vi.fn(),
  startInstall: vi.fn(),
  uploadOpen: vi.fn(),
}));
vi.mock('./stu', () => ({
  fetchStu: vi.fn(),
  newestBoards: vi.fn(),
  newestFeed: vi.fn(),
  sendStu: vi.fn(),
}));
vi.mock('../../lib/install/network', async (actual) => ({
  ...(await actual<typeof import('../../lib/install/network')>()),
  viaNetwork: vi.fn(),
}));

import { install, packageOnce, prepare, takes, type Phase } from './flow';
import { installT } from './messages';
import { runsSoundTap, startInstall, uploadOpen } from '../../lib/install/stock';
import { RESTART_WAIT_MS, viaNetwork } from '../../lib/install/network';
import { fetchStu, newestBoards, newestFeed, sendStu } from './stu';

const SPEAKER = '10.0.0.20';
const SOUNDTAP_AP = '192.168.42.1';
const t = installT('en');

// What the wizard is shown, and a way to leave it.
function sink() {
  const phases: Phase[] = [];
  const out = { phases, logs: [] as string[], left: false };
  return {
    out,
    sink: {
      phase: (p: Phase) => phases.push(p),
      log: (line: string) => out.logs.push(line),
      cancelled: () => out.left,
    },
  };
}
const kinds = (phases: Phase[]) => phases.map((p) => p.kind);
// SoundTap answers at these addresses (the install is done there).
const soundTapAt = (...hosts: string[]) => {
  vi.mocked(runsSoundTap).mockImplementation(async (h) => hosts.includes(h));
};

beforeEach(() => {
  vi.useFakeTimers();
  vi.mocked(viaNetwork).mockResolvedValue(false);
  vi.mocked(uploadOpen).mockImplementation(async (h) => h === SPEAKER);
  vi.mocked(runsSoundTap).mockResolvedValue(false);
  vi.mocked(fetchStu).mockImplementation(async (onPercent) => {
    onPercent(100);
    return { uri: 'file:///SoundTap-1.0.0.stu', name: 'SoundTap-1.0.0.stu', size: 40e6 };
  });
  vi.mocked(sendStu).mockImplementation(async (_host, _stu, onProgress) => {
    onProgress(10, 40);
    onProgress(0, 0);
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
});

describe('install', () => {
  it('lets the speaker download SoundTap itself when it can', async () => {
    vi.mocked(viaNetwork).mockResolvedValue(true);
    soundTapAt(SPEAKER);
    const { out, sink: s } = sink();
    await install(SPEAKER, s, t);
    expect(out.phases).toEqual([
      { kind: 'restart', via: 'network' },
      { kind: 'done', ip: SPEAKER, via: 'network' },
    ]);
    expect(uploadOpen).not.toHaveBeenCalled();
    expect(fetchStu).not.toHaveBeenCalled();
  });

  it('asks the speaker to download the newest release from its own feed', async () => {
    vi.mocked(newestFeed).mockResolvedValue('https://example.invalid/v1.0.0/soundtouch');
    vi.mocked(startInstall).mockResolvedValue(true);
    vi.mocked(viaNetwork).mockImplementation(async (ip, _sink, _t, api) => {
      const started = await api?.startInstall(ip);
      return started === true;
    });
    soundTapAt(SPEAKER);
    await install(SPEAKER, sink().sink, t);
    expect(startInstall).toHaveBeenCalledWith(SPEAKER, 'https://example.invalid/v1.0.0/soundtouch');
  });

  it('starts nothing once the owner left while the app looked up the feed', async () => {
    const { out, sink: s } = sink();
    vi.mocked(newestFeed).mockImplementation(async () => {
      out.left = true;
      return 'https://example.invalid/v1.0.0/soundtouch';
    });
    vi.mocked(startInstall).mockResolvedValue(true);
    vi.mocked(viaNetwork).mockImplementation(async (ip, _sink, _t, api) => {
      const started = await api?.startInstall(ip);
      return started === true;
    });
    await install(SPEAKER, s, t);
    expect(startInstall).not.toHaveBeenCalled();
    expect(sendStu).not.toHaveBeenCalled();
  });

  it('sends nothing once the owner left during the download', async () => {
    const { out, sink: s } = sink();
    vi.mocked(fetchStu).mockImplementation(async () => {
      out.left = true;
      return { uri: 'file:///SoundTap-1.0.0.stu', name: 'SoundTap-1.0.0.stu', size: 40e6 };
    });
    await install(SPEAKER, s, t);
    expect(sendStu).not.toHaveBeenCalled();
    expect(kinds(out.phases)).not.toContain('restart');
  });

  it('sends the package to the update page when the network route fails', async () => {
    soundTapAt(SPEAKER);
    const { out, sink: s } = sink();
    await install(SPEAKER, s, t);
    expect(viaNetwork).toHaveBeenCalledWith(SPEAKER, s, t, expect.anything());
    expect(sendStu).toHaveBeenCalledWith(SPEAKER, expect.anything(), expect.any(Function));
    expect(out.phases).toEqual([
      { kind: 'fetch', percent: 0 },
      { kind: 'fetch', percent: 100 },
      { kind: 'send', percent: 25, sent: 10, total: 40 },
      { kind: 'send', percent: 0, sent: 0, total: 0 },
      { kind: 'restart', via: 'upload' },
      { kind: 'done', ip: SPEAKER, via: 'upload' },
    ]);
    expect(out.logs).toContain(t('logSent'));
  });

  it('goes straight to setup mode for a speaker the search did not find', async () => {
    vi.mocked(uploadOpen).mockImplementation(async (h) => h === '192.168.1.1');
    soundTapAt(SOUNDTAP_AP);
    const { out, sink: s } = sink();
    await install(null, s, t);
    expect(viaNetwork).not.toHaveBeenCalled();
    expect(vi.mocked(uploadOpen).mock.calls.map(([h]) => h)).toEqual(['192.0.2.1', '192.168.1.1']);
    expect(sendStu).toHaveBeenCalledWith('192.168.1.1', expect.anything(), expect.any(Function));
    expect(out.phases.at(-1)).toEqual({ kind: 'done', ip: SOUNDTAP_AP, via: 'upload' });
  });

  it('asks for setup mode, and waits for it, when no update page answers', async () => {
    vi.mocked(uploadOpen).mockResolvedValue(false);
    soundTapAt(SPEAKER);
    const { out, sink: s } = sink();
    const running = install(SPEAKER, s, t);
    await vi.advanceTimersByTimeAsync(10_000);
    // The package is on the phone before it leaves the internet for the speaker's network.
    expect(kinds(out.phases)).toEqual(['fetch', 'fetch', 'ap']);
    vi.mocked(uploadOpen).mockImplementation(async (h) => h === '192.0.2.1');
    await vi.advanceTimersByTimeAsync(3000);
    await running;
    expect(kinds(out.phases).slice(2, 4)).toEqual(['ap', 'send']);
    expect(sendStu).toHaveBeenCalledWith('192.0.2.1', expect.anything(), expect.any(Function));
    expect(out.phases.at(-1)).toEqual({ kind: 'done', ip: SPEAKER, via: 'upload' });
  });

  it('stops when the owner left after the network route', async () => {
    const { out, sink: s } = sink();
    vi.mocked(viaNetwork).mockImplementation(async () => {
      out.left = true;
      return false;
    });
    await install(SPEAKER, s, t);
    expect(uploadOpen).not.toHaveBeenCalled();
    expect(out.phases).toEqual([]);
  });

  it('asks the owner to join the setup network once the speaker stays away', async () => {
    const { out, sink: s } = sink();
    const running = install(SPEAKER, s, t);
    await vi.advanceTimersByTimeAsync(57_000);
    expect(kinds(out.phases)).not.toContain('join');
    await vi.advanceTimersByTimeAsync(6000);
    expect(kinds(out.phases).filter((k) => k === 'join')).toHaveLength(1);
    soundTapAt(SOUNDTAP_AP);
    await vi.advanceTimersByTimeAsync(3000);
    await running;
    expect(kinds(out.phases).filter((k) => k === 'join')).toHaveLength(1);
    expect(out.phases.at(-1)).toEqual({ kind: 'done', ip: SOUNDTAP_AP, via: 'upload' });
    expect(out.logs.at(-1)).toBe(t('logDone', { ip: SOUNDTAP_AP }));
  });

  it('gives a speaker that downloads it itself longer before asking to join', async () => {
    vi.mocked(viaNetwork).mockResolvedValue(true);
    const { out, sink: s } = sink();
    const running = install(SPEAKER, s, t);
    await vi.advanceTimersByTimeAsync(3 * 60_000);
    expect(kinds(out.phases)).toEqual(['restart']);
    await vi.advanceTimersByTimeAsync(2 * 60_000);
    expect(kinds(out.phases)).toEqual(['restart', 'join']);
    out.left = true;
    await vi.advanceTimersByTimeAsync(3000);
    await running;
    expect(kinds(out.phases)).toEqual(['restart', 'join']);
  });

  it('fails, so it can be tried again, once SoundTap stays away the whole wait', async () => {
    vi.mocked(viaNetwork).mockResolvedValue(true);
    const { out, sink: s } = sink();
    const running = install(SPEAKER, s, t);
    await vi.advanceTimersByTimeAsync(RESTART_WAIT_MS + 3000);
    await running;
    expect(kinds(out.phases)).toEqual(['restart', 'join', 'failed']);
    expect(out.phases.at(-1)).toEqual({ kind: 'failed', why: t('whyNotBack') });
  });

  it('shows a failure with its reason', async () => {
    vi.mocked(fetchStu).mockRejectedValue(new Error('GitHub 403'));
    const { out, sink: s } = sink();
    await install(SPEAKER, s, t);
    expect(out.phases.at(-1)).toEqual({ kind: 'failed', why: 'GitHub 403' });
    expect(out.logs.at(-1)).toBe(t('logUploadFailed', { why: 'GitHub 403' }));
  });
});

describe('packageOnce', () => {
  it('keeps the package for a second try on the network of the speaker', async () => {
    vi.mocked(sendStu).mockRejectedValueOnce(new Error('the connection broke'));
    soundTapAt(SOUNDTAP_AP);
    vi.mocked(uploadOpen).mockImplementation(async (h) => h === '192.0.2.1');
    const stuOf = packageOnce();
    const { out, sink: s } = sink();
    await install(null, s, t, stuOf);
    expect(out.phases.at(-1)).toEqual({ kind: 'failed', why: 'the connection broke' });
    await install(null, s, t, stuOf);
    expect(out.phases.at(-1)).toEqual({ kind: 'done', ip: SOUNDTAP_AP, via: 'upload' });
    expect(fetchStu).toHaveBeenCalledTimes(1);
  });

  it('downloads again after a download that failed', async () => {
    vi.mocked(fetchStu).mockRejectedValueOnce(new Error('GitHub 403'));
    const stuOf = packageOnce();
    await expect(stuOf(vi.fn())).rejects.toThrow('GitHub 403');
    await expect(stuOf(vi.fn())).resolves.toMatchObject({ name: 'SoundTap-1.0.0.stu' });
  });
});

// A speaker the search did not find.
describe('prepare', () => {
  it('downloads first, then waits for the speaker in setup mode', async () => {
    vi.mocked(uploadOpen).mockResolvedValue(false);
    const { out, sink: s } = sink();
    const ready = prepare(s, t, packageOnce());
    await vi.advanceTimersByTimeAsync(4000);
    expect(kinds(out.phases)).toEqual(['fetch', 'fetch', 'ap']);
    vi.mocked(uploadOpen).mockResolvedValue(true);
    await vi.advanceTimersByTimeAsync(3000);
    expect(await ready).toBe(true);
    expect(sendStu).not.toHaveBeenCalled();
  });

  it('goes on looking for setup mode for as long as the wizard is open', async () => {
    vi.mocked(uploadOpen).mockResolvedValue(false);
    const { out, sink: s } = sink();
    const ready = prepare(s, t, packageOnce());
    const sent = install(SPEAKER, s, t);
    // The owner went to fetch the speaker, or the phone slept.
    await vi.advanceTimersByTimeAsync(31 * 60_000);
    expect(out.phases.at(-1)).toEqual({ kind: 'ap' });
    vi.mocked(uploadOpen).mockResolvedValue(true);
    soundTapAt(SPEAKER);
    await vi.advanceTimersByTimeAsync(3000);
    expect(await ready).toBe(true);
    await sent;
    expect(sendStu).toHaveBeenCalledOnce();
    expect(out.phases.at(-1)).toMatchObject({ kind: 'done' });
  });

  it('stops looking for setup mode once the owner left', async () => {
    vi.mocked(uploadOpen).mockResolvedValue(false);
    const { out, sink: s } = sink();
    const ready = prepare(s, t, packageOnce());
    const sent = install(SPEAKER, s, t);
    await vi.advanceTimersByTimeAsync(31 * 60_000);
    out.left = true;
    await vi.advanceTimersByTimeAsync(3000);
    expect(await ready).toBe(false);
    await sent;
    expect(sendStu).not.toHaveBeenCalled();
  });

  it('says there is no internet instead of asking for setup mode', async () => {
    vi.mocked(fetchStu).mockRejectedValue(new TypeError('Network request failed'));
    const { out, sink: s } = sink();
    expect(await prepare(s, t, packageOnce())).toBe(false);
    expect(out.phases.at(-1)).toEqual({ kind: 'failed', why: t('whyRelease') });
    expect(uploadOpen).not.toHaveBeenCalled();
  });

  it('stops once the owner left during the download', async () => {
    const { out, sink: s } = sink();
    out.left = true;
    expect(await prepare(s, t, packageOnce())).toBe(false);
    expect(kinds(out.phases)).not.toContain('ap');
  });
});

// The app can be out before the first release for an untested model (ADR 0146).
describe('takes', () => {
  const st30 = {
    name: 'Zolder',
    type: 'SoundTouch 30',
    deviceID: 'A0F6FD000030',
    moduleType: 'sm2',
    untested: true,
  };

  it('asks nothing for a tested model, or one that is not known', async () => {
    const { sink: s } = sink();
    expect(await takes({ ...st30, type: 'SoundTouch 10', untested: false }, s, t, null)).toBe(true);
    expect(await takes(null, s, t, null)).toBe(true);
    expect(newestBoards).not.toHaveBeenCalled();
  });

  it('goes on once the newest release names the speaker', async () => {
    vi.mocked(newestBoards).mockResolvedValue(['0x0920', '0x093C']);
    const { out, sink: s } = sink();
    expect(await takes(st30, s, t, null)).toBe(true);
    expect(out.phases).toEqual([]);
  });

  it('says that the newest version does not go onto this model yet', async () => {
    vi.mocked(newestBoards).mockResolvedValue(['0x0920', '0x0924']);
    const { out, sink: s } = sink();
    expect(await takes(st30, s, t, null)).toBe(false);
    expect(out.phases).toEqual([{ kind: 'failed', why: t('whyNotYet') }]);
  });

  it('says that there is no internet rather than that it does not fit', async () => {
    vi.mocked(newestBoards).mockRejectedValue(new TypeError('Network request failed'));
    const { out, sink: s } = sink();
    expect(await takes(st30, s, t, null)).toBe(false);
    expect(out.phases).toEqual([{ kind: 'failed', why: t('whyRelease') }]);
  });

  it('knows it in setup mode from what came with the package', async () => {
    const stu = { uri: 'file:///a.stu', name: 'a.stu', size: 1 };
    vi.mocked(fetchStu).mockResolvedValue({ ...stu, boards: ['0x0920'] });
    const { out, sink: s } = sink();
    expect(await takes(st30, s, t, packageOnce())).toBe(false);
    expect(out.phases).toEqual([{ kind: 'failed', why: t('whyNotYet') }]);
    // Not known: the package itself refuses a speaker it is not for.
    vi.mocked(fetchStu).mockResolvedValue(stu);
    expect(await takes(st30, s, t, packageOnce())).toBe(true);
    expect(newestBoards).not.toHaveBeenCalled();
  });
});
