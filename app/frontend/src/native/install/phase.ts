// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { modelKey } from '../../components/molecules/ModelArt/model';
import type { StockSpeaker, UpdateState } from '../../lib/install/stock';
import type { Phase } from './flow';
import type { InstallKey } from './messages';

// The one figure the owner sees: how far the whole install is, and what it does now in
// plain words. Over the network that is the speaker's own figure; through setup mode the
// app's download is the first 40 % and the upload the rest.
export function progress(phase: Phase): { percent: number; status: InstallKey } {
  const byState: Record<UpdateState, InstallKey> = {
    idle: 'preparing',
    checking: 'preparing',
    downloading: 'downloading',
    authenticating: 'installing',
    installing: 'installing',
    completed: 'restarting',
  };
  switch (phase.kind) {
    case 'http':
      return { percent: phase.percent, status: byState[phase.state] };
    case 'fetch':
      return { percent: phase.percent * 0.4, status: 'downloading' };
    case 'send':
      return { percent: 40 + phase.percent * 0.6, status: 'installing' };
    case 'restart':
    case 'done':
      return { percent: 100, status: 'restarting' };
    case 'reach':
    case 'ap':
    case 'join':
    case 'failed':
    default:
      return { percent: 0, status: 'preparing' };
  }
}

// The wizard's screen for a phase, which slides in as it comes: the phases that only move the
// figure on share one. Before the first it is what the wizard waits for: an address, a yes, or
// the speaker's setup mode.
export function screenOf(phase: Phase | null, asking: boolean, confirming: boolean): string {
  if (asking) return 'address';
  if (confirming) return 'confirm';
  const kind = phase?.kind ?? 'ap';
  return kind === 'ap' || kind === 'join' || kind === 'done' || kind === 'failed' ? kind : 'run';
}

// Whether the install may still be left without a trace: nothing is written to the speaker
// before it downloads SoundTap itself or the app sends it.
export function stoppable(phase: Phase | null): boolean {
  if (phase === null) return true;
  switch (phase.kind) {
    case 'reach':
    case 'fetch':
    case 'ap':
    case 'join':
    case 'done':
    case 'failed':
      return true;
    case 'http':
      return phase.state === 'idle' || phase.state === 'checking';
    case 'send':
    case 'restart':
    default:
      return false;
  }
}

// The network a speaker opens once SoundTap is on it without Wi-Fi: SoundTap, its model and
// the end of its MAC, as the speaker's init names it (device_identity in model.sh). Null when the search did not
// tell the MAC.
export function setupNetwork(speaker: StockSpeaker | null): string | null {
  const mac = speaker?.deviceID.toUpperCase() ?? '';
  if (!/^[0-9A-F]{12}$/u.test(mac)) return null;
  const type = speaker?.type ?? '';
  const label = /(?:SoundTouch |^ST)30$/u.test(type) ? 'ST30' : modelKey(type).toUpperCase();
  return `SoundTap ${label} ${mac.slice(-6)}`;
}

// Which speaker the wizard is for: one the search found (its address, and what Bose's
// software told about it), or one it did not find, which the owner puts in setup mode.
// Without one the wizard asks for an address.
export type InstallTarget = { ip: string; speaker: StockSpeaker | null } | 'unseen';

// undefined: not asked yet; null: Bose's software did not answer (setup mode may still).
export function firstSpeaker(target: InstallTarget | undefined): StockSpeaker | null | undefined {
  if (target === undefined) return undefined;
  return target === 'unseen' ? null : target.speaker;
}
