// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import {
  runsSoundTap,
  SETUP_GATEWAYS,
  startInstall,
  stockClock,
  stockInfo,
  untestedBoards,
  updateStatus,
  uploadOpen,
  type StockSpeaker,
} from '../../lib/install/stock';
import { noConnection } from '../../lib/base';
import { fetchStu, newestBoards, newestFeed, sendStu, type Stu } from './stu';
import type { InstallT } from './messages';
import {
  until,
  viaNetwork,
  RESTART_WAIT_MS,
  type Network,
  type Sink,
  type Route,
} from '../../lib/install/network';
export type { Phase, Route, Sink } from '../../lib/install/network';
// Restarted without Wi-Fi, SoundTap opens its own setup network (named after the speaker,
// starting with "SoundTap") at this address; the phone has to join it. Asked for once the
// speaker stays away this long: soon after an upload through setup mode, whose network is
// gone then, later after the network route (a SoundTouch 20 may join by itself).
const SOUNDTAP_AP = '192.168.42.1';
const JOIN_AFTER_MS = { upload: 60_000, network: 4 * 60_000 } as const;

// Bose's software on the speaker, asked to download the newest release from its own feed. The
// owner may leave the wizard while the app looks that feed up: then nothing reaches the speaker.
const network = (sink: Pick<Sink, 'cancelled'>): Network => ({
  stockClock,
  stockInfo,
  startInstall: async (ip) => {
    const feed = await newestFeed();
    if (sink.cancelled()) return false;
    return startInstall(ip, feed);
  },
  updateStatus,
});

// SoundTap's package, downloaded once: the setup network has no internet, so it is on the phone
// before the phone joins it, and a second try there does not download it again.
export type Package = (onPercent: (percent: number) => void) => Promise<Stu>;
export function packageOnce(): Package {
  let kept: Promise<Stu> | null = null;
  return async (onPercent) => {
    if (kept === null) {
      onPercent(0);
      kept = fetchStu(onPercent);
      // Failed: the next try downloads again.
      kept.catch(() => {
        kept = null;
      });
    }
    return kept;
  };
}

// Why an install failed, for the owner: no connection to GitHub reads as that.
function reason(e: unknown, t: InstallT): string {
  if (noConnection(e)) return t('whyRelease');
  return e instanceof Error ? e.message : String(e);
}

// Whether the newest release goes onto this speaker. The app can be out before the first release
// for an untested model (ADR 0146), and an older package refuses such a speaker before it writes
// anything: the owner would wait for a restart that never comes. So the release's own feed has to
// name the speaker first. In setup mode there is no internet, and what came with the package
// says it; when nothing says it, the package itself still refuses.
export async function takes(
  speaker: StockSpeaker | null,
  sink: Pick<Sink, 'cancelled' | 'phase'>,
  t: InstallT,
  stuOf: Package | null
): Promise<boolean> {
  const ids = speaker === null ? [] : untestedBoards(speaker);
  if (ids.length === 0) return true;
  try {
    const boards = stuOf === null ? await newestBoards() : (await stuOf(() => undefined)).boards;
    if (sink.cancelled()) return false;
    if (boards === undefined || ids.some((id) => boards.includes(id))) return true;
    sink.phase({ kind: 'failed', why: t('whyNotYet') });
  } catch (e) {
    sink.phase({ kind: 'failed', why: reason(e, t) });
  }
  return false;
}

// What Bose's software tells about the speaker whose setup network the phone is on; null when it
// tells nothing.
export async function setupSpeaker(): Promise<StockSpeaker | null> {
  const answers = await Promise.all(SETUP_GATEWAYS.map(async (ip) => stockInfo(ip)));
  return answers.find((speaker) => speaker !== null) ?? null;
}

// The speaker's update page, on its setup network or at its own address.
async function uploadPageNow(ip: string): Promise<string | null> {
  for (const host of [ip, ...SETUP_GATEWAYS].filter(Boolean)) {
    // eslint-disable-next-line no-await-in-loop -- the first host that answers wins
    if (await uploadOpen(host)) return host;
  }
  return null;
}

// Waits for a speaker in setup mode: the owner puts it there and joins its network. For as long
// as the wizard is open: its page asks for setup mode until then, and a wait that ended (half an
// hour of looking for the speaker, or a phone that slept) left that page up with nobody looking.
async function findUploadPage(ip: string, sink: Pick<Sink, 'cancelled'>): Promise<string | null> {
  let at: string | null = null;
  await until(sink, Infinity, async () => {
    at = await uploadPageNow(ip);
    return at !== null;
  });
  return at;
}

// A speaker the search did not find: the package first, then the way to setup mode. True once
// the speaker answers there; the wizard then asks whether SoundTap may replace Bose's software.
export async function prepare(
  sink: Pick<Sink, 'cancelled' | 'phase'>,
  t: InstallT,
  stuOf: Package
): Promise<boolean> {
  try {
    await stuOf((percent) => sink.phase({ kind: 'fetch', percent }));
  } catch (e) {
    sink.phase({ kind: 'failed', why: reason(e, t) });
    return false;
  }
  if (sink.cancelled()) return false;
  sink.phase({ kind: 'ap' });
  return (await findUploadPage('', sink)) !== null;
}

async function viaSetupMode(
  ip: string,
  sink: Sink,
  t: InstallT,
  stuOf: Package
): Promise<string | null> {
  const stu = await stuOf((percent) => sink.phase({ kind: 'fetch', percent }));
  // Left while the app downloaded: the wizard is gone, so nothing may reach the speaker.
  if (sink.cancelled()) return null;
  sink.log(t('logRelease', { name: stu.name }));
  sink.log(t('logFetched', { mb: (stu.size / 1e6).toFixed(1) }));
  let host = await uploadPageNow(ip);
  if (host === null) {
    sink.phase({ kind: 'ap' });
    host = await findUploadPage(ip, sink);
  }
  if (host === null || sink.cancelled()) return null;
  sink.log(t('logUpload', { ip: host }));
  await sendStu(host, stu, (sent, total) =>
    sink.phase({
      kind: 'send',
      percent: total > 0 ? Math.round((sent / total) * 100) : 0,
      sent,
      total,
    })
  );
  sink.log(t('logSent'));
  return host;
}

// ip null: a speaker the app has not found, put in setup mode by the owner; only its update
// page answers then, so the network route is not tried.
export async function install(
  ip: string | null,
  sink: Sink,
  t: InstallT,
  stuOf: Package = packageOnce()
): Promise<void> {
  try {
    let host = ip ?? SETUP_GATEWAYS[0];
    let via: Route = 'network';
    if (ip === null || !(await viaNetwork(ip, sink, t, network(sink)))) {
      via = 'upload';
      if (sink.cancelled()) return;
      const sent = await viaSetupMode(ip ?? '', sink, t, stuOf);
      if (sent === null) return;
      host = sent;
    }
    sink.phase({ kind: 'restart', via });
    const since = Date.now();
    let asked = false;
    let at = '';
    const back = await until(sink, RESTART_WAIT_MS, async () => {
      for (const h of new Set([host, ip ?? host, SOUNDTAP_AP])) {
        // eslint-disable-next-line no-await-in-loop -- one address after another, first wins
        if (await runsSoundTap(h)) {
          at = h;
          return true;
        }
      }
      if (!asked && Date.now() - since > JOIN_AFTER_MS[via]) {
        asked = true;
        sink.phase({ kind: 'join' });
      }
      return false;
    });
    if (back) {
      sink.log(t('logDone', { ip: at }));
      sink.phase({ kind: 'done', ip: at, via });
    } else if (!sink.cancelled()) {
      // Past the wait, the wizard would wait on for good: say so, and offer to try again.
      sink.log(t('whyNotBack'));
      sink.phase({ kind: 'failed', why: t('whyNotBack') });
    }
  } catch (e) {
    const why = reason(e, t);
    sink.log(t('logUploadFailed', { why }));
    sink.phase({ kind: 'failed', why });
  }
}
