// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getJSON, send } from './http';
import { statusOf } from '../failure';
import type { MultiroomClient, SpeakerDevice } from '../types';

// The snapcast clients on a speaker's server; null when it runs none (or is unreachable).
export async function getMultiroom(speaker?: string): Promise<MultiroomClient[] | null> {
  try {
    return await getJSON<MultiroomClient[]>('/api/multiroom', speaker);
  } catch {
    return null;
  }
}

// The other devices in a speaker's list (a row whose kind is not soundtap): put one in the
// group or take it out, set its volume, or forget one that is gone. `speaker` is the
// leader whose list it is.
const clientPath = (id: string) => `/api/multiroom/clients/${encodeURIComponent(id)}`;

export async function setClientMember(
  id: string,
  member: boolean,
  speaker?: string
): Promise<unknown> {
  return send(`${clientPath(id)}/membership`, 'PUT', { member }, speaker);
}

export async function setClientVolume(
  id: string,
  volume: { percent: number; muted: boolean },
  speaker?: string
): Promise<unknown> {
  return send(`${clientPath(id)}/volume`, 'PUT', volume, speaker);
}

export async function forgetClient(id: string, speaker?: string): Promise<unknown> {
  return send(clientPath(id), 'DELETE', undefined, speaker);
}

// How much later (or, below zero, earlier) an output of another kind plays than the leader,
// in milliseconds: what its own buffer adds or takes away.
export async function setClientDelay(
  id: string,
  delayMs: number,
  speaker?: string
): Promise<unknown> {
  return send(`${clientPath(id)}/delay`, 'PUT', { delayMs }, speaker);
}

// Ask the leader to look for outputs of another kind for a little while: what it finds
// comes with the next reads of its list. A leader from before outputs has no such call,
// which is no failure.
export async function findOutputs(speaker?: string): Promise<void> {
  await send('/api/multiroom/find', 'POST', undefined, speaker).catch(() => undefined);
}

// Ask the leader to look for Bluetooth speakers and headphones in pairing mode. It looks for
// 15 seconds; what it finds comes with the reads of its list for half a minute after, and
// switching one on pairs it. 'cannot' when the leader cannot play to Bluetooth devices,
// 'failed' when it could not be asked.
export async function findBluetoothOutputs(
  speaker?: string
): Promise<'started' | 'cannot' | 'failed'> {
  try {
    await send('/api/multiroom/bluetooth/find', 'POST', undefined, speaker);
    return 'started';
  } catch (err) {
    return statusOf(err) === 404 ? 'cannot' : 'failed';
  }
}

export async function getDevices(): Promise<SpeakerDevice[]> {
  const body = await getJSON<{ devices?: SpeakerDevice[] }>('/api/devices');
  return body.devices ?? [];
}

// Ask another speaker to play what this one is playing. This speaker places the call: a
// page may not talk to a second speaker, and the address the other one needs is this one's.
// `speaker` is the one that will lead: the invited one follows it.
export async function inviteSpeaker(ip: string, speaker?: string): Promise<unknown> {
  return send('/api/multiroom/invite', 'POST', { ip }, speaker);
}

// Put a speaker on another one's stream, or with an empty host back on its own. This is
// how a speaker leaves a group: the leader cannot drop it, only the speaker can stop
// following.
export async function followSpeaker(host: string, speaker?: string): Promise<unknown> {
  return send('/api/multiroom/follow', 'POST', { host }, speaker);
}

// What a speaker plays of a stereo source: both channels, one as half of a stereo pair, or
// both mixed to mono.
export type Channel = 'stereo' | 'left' | 'right' | 'mono';

export async function getChannel(speaker?: string): Promise<Channel | null> {
  try {
    return (await getJSON<{ channel: Channel }>('/api/channel', speaker)).channel;
  } catch {
    return null;
  }
}

export async function setChannel(channel: Channel, speaker?: string): Promise<unknown> {
  return send('/api/channel', 'PUT', { channel }, speaker);
}
