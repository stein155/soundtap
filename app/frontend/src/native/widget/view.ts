// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { getDevices, getNowPlaying, getPresets } from '../../lib/api';
import { initials, logoURL, stationColor } from '../../lib/artwork';
import type { TranslateFn } from '../../lib/i18n';
import { absolute } from '../../lib/origin';
import {
  controllable,
  describePlayback,
  failText,
  sourceName,
  type PlaybackView,
  type Transport,
} from '../../lib/playback';
import { derivePlayer } from '../../lib/speakerPlayer';
import { byName } from '../../lib/rooms';
import { activePresetIndex, rowState, type RowState } from '../../lib/station';
import { PREF, readPref } from '../../lib/storage';
import type { NowPlaying, Preset, SpeakerDevice } from '../../lib/types';

interface WidgetPreset {
  name: string;
  logo: string | null;
}

// What a widget shows of its speaker, as plain values: it is kept on the phone (store.ts).
export interface WidgetView {
  // The speaker all of this is of, by its id; '' before one was asked.
  id: string;
  speakerName: string;
  model: string;
  // The six presets; null for an empty one.
  presets: (WidgetPreset | null)[];
  // The preset that plays or starts, counted from 0; -1 for none.
  active: number;
  state: RowState;
  // Whether the bar shows a player; without one it shows the speaker.
  playing: boolean;
  title: string;
  // Beside the speaker's name under what plays, or alone under the speaker's name.
  line: string;
  // The artwork: an image over a lettermark, or the glyph of an input.
  art: string | null;
  mark: string;
  markColor: string;
  input: 'bluetooth' | 'aux' | 'tv' | null;
  // What the bar's button does; null when there is nothing to stop or resume.
  button: Exclude<Transport, 'play'> | null;
  // Whether the speaker's own keys take the pause (a phone's player on Bluetooth, or a
  // podcast), else Spotify. Named for the phone, the first to pause this way: kept views have it.
  phone: boolean;
  offline: boolean;
}

const NO_PRESETS: null[] = [null, null, null, null, null, null];

export const emptyView = (t: TranslateFn): WidgetView => ({
  id: '',
  speakerName: '',
  model: '',
  presets: NO_PRESETS,
  active: -1,
  state: 'idle',
  playing: false,
  title: '',
  line: t('connecting'),
  art: null,
  mark: '',
  markColor: stationColor(null),
  input: null,
  button: null,
  phone: false,
  offline: false,
});

// The line beside the speaker's name: why a station failed, that it is paused, the song or
// the artist, or else the source.
function lineOf(now: NowPlaying | null, shown: PlaybackView, t: TranslateFn): string {
  if (shown.artwork.kind === 'speaker') return shown.title;
  return failText(now, t) ?? (shown.paused ? t('paused') : shown.detail || sourceName(shown, t));
}

// The part of the view that says what plays.
function playing(now: NowPlaying | null, presets: (Preset | null)[], t: TranslateFn, to: string) {
  const shown = describePlayback(now, t, to);
  const { station, status } = derivePlayer(null, now, presets, null);
  const { artwork, transport } = shown;
  const isStation = artwork.kind === 'station';
  return {
    active: activePresetIndex(presets, station),
    state: rowState(status),
    playing: artwork.kind !== 'speaker',
    title: shown.title,
    line: lineOf(now, shown, t),
    art: isStation && artwork.src !== null ? absolute(artwork.src) : null,
    // By the name, as a preset's own: the two are beside each other here.
    mark: isStation ? initials(shown.title) : '',
    markColor: stationColor(isStation ? shown.title : null),
    input: artwork.kind === 'station' || artwork.kind === 'speaker' ? null : artwork.kind,
    button: controllable(shown) && transport !== 'play' ? transport : null,
    phone: artwork.kind === 'bluetooth' || now?.podcast !== undefined,
  };
}

function onPreset(preset: Preset | null, speaker: string): WidgetPreset | null {
  if (preset === null) return null;
  const logo = logoURL(preset, speaker);
  return { name: preset.name.trim() || '?', logo: logo === null ? null : absolute(logo) };
}

// The speaker last used in the app, '' for none yet.
export const lastUsed = (): string => readPref(PREF.device) ?? '';

// The speaker of a widget nobody chose one for: the one last used in the app, else the first
// by name. Without a list it stays the last used: another speaker must not take its taps.
export function usualSpeaker(devices: readonly SpeakerDevice[]): string {
  const last = lastUsed();
  if (devices.length === 0 || devices.some((d) => d.id === last)) return last;
  return [...devices].sort(byName).at(0)?.id ?? '';
}

// The id a widget's speaker is asked by.
export async function addressOf(speaker: string, devices = getDevices()): Promise<string> {
  return speaker === '' ? usualSpeaker(await devices.catch(() => [])) : speaker;
}

// Asks a speaker what it is called, what is on its presets and what plays. One that does not
// answer keeps what was last known of it, marked as not responding.
export async function askSpeaker(
  speaker: string,
  before: WidgetView,
  t: TranslateFn
): Promise<WidgetView> {
  const asked = getDevices();
  const address = await addressOf(speaker, asked);
  const [devices, presets, now] = await Promise.all([
    asked.catch(() => []),
    getPresets(address),
    getNowPlaying(address),
  ]);
  const device = devices.find((d) => d.id === address);
  const known = {
    speakerName: device?.name ?? before.speakerName,
    model: device?.model ?? before.model,
  };
  if (presets === null || now === null) {
    // What is kept may be of the speaker that stood in: then it keeps that one's name too.
    const id = speaker || before.id || address;
    const named = id === address ? known : {};
    return { ...before, ...named, id, active: -1, state: 'idle', playing: false, offline: true };
  }
  return {
    ...playing(now, presets, t, address),
    ...known,
    id: address,
    presets: presets.map((p) => onPreset(p, address)),
    offline: false,
  };
}

// A preset the moment it is tapped, before the speaker has answered.
export function startingPreset(before: WidgetView, index: number, t: TranslateFn): WidgetView {
  const name = before.presets[index]?.name ?? '';
  return {
    ...before,
    active: index,
    state: 'starting',
    playing: true,
    title: name,
    line: t('connecting'),
    art: null,
    input: null,
    mark: initials(name),
    markColor: stationColor(name),
    button: null,
    offline: false,
  };
}

// The bar's button the moment it is tapped: what stops is gone, what pauses can resume.
export function afterButton(before: WidgetView, t: TranslateFn): WidgetView {
  const quiet = { ...before, active: -1, state: 'idle' as const };
  if (before.button === 'pause') return { ...quiet, button: 'resume', line: t('paused') };
  if (before.button === 'resume') return { ...quiet, button: 'pause', line: t('connecting') };
  return { ...quiet, playing: false, button: null, line: t('silent') };
}
