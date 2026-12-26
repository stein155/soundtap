// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { initials, logoURL, stationColor } from './artwork';
import { SOURCE_DESCRIPTION, SOURCE_LABEL, sourceOf, stationOf, type Source } from './rooms';
import type { I18nKey, TranslateFn } from './i18n';
import { failKey } from './podcastRef';
import type { NowPlaying } from './types';

// What the artwork square shows: a station's logo on its colour, an input's glyph, or
// the speaker itself.
export type Artwork =
  | { kind: 'station'; src: string | null; initials: string; color: string }
  | { kind: 'bluetooth' | 'aux' | 'tv' | 'speaker' };

// The one transport control a room offers: Spotify, a podcast and a phone's player on
// Bluetooth can pause and resume, everything else that plays can only stop, and a silent room starts.
export type Transport = 'play' | 'pause' | 'resume' | 'stop';

// What plays offers: Spotify, a podcast or a phone's player pauses and resumes, the rest stops.
function transportOf(station: { spotify: boolean; podcast?: boolean; paused: boolean }): Transport {
  if (!station.spotify && station.podcast !== true) return 'stop';
  return station.paused ? 'resume' : 'pause';
}

// The line under radio that names no song: live, or paused; nothing for the rest.
function quietTail(radio: boolean, paused: boolean, t: TranslateFn): string {
  if (radio) return t('liveShort');
  return paused ? t('paused') : '';
}

export interface PlaybackView {
  artwork: Artwork;
  // The name of what plays (or of the input); "Silent"/"Standby" when nothing does.
  title: string;
  // The second line: artist and track, or what the input is.
  detail: string;
  // The short status of a room card: "Paused · NPO 3FM", "AUX", "Silent".
  status: string;
  // Something is audibly playing right now (equalizer bars).
  live: boolean;
  // A station or a phone's player was paused and can resume.
  paused: boolean;
  isSpotify: boolean;
  skips: boolean; // next and previous do something
  // The raw source of a station (TUNEIN, SPOTIFY, AIRPLAY, UPNP, ...); empty for inputs.
  source: string;
  transport: Transport;
}

// The speaker reports the name given to its AUX input in place of "AUX".
// A soundbar input reports which one (HDMI 1, Optical 1, ...) the same way.
function inputName(now: NowPlaying | null, source: Exclude<Source, 'wifi'>) {
  if (source === 'aux') return now?.stationName === 'AUX' ? '' : now?.stationName;
  return source === 'tv' || source === 'hdmi' ? now?.stationName : '';
}

// A phone on Bluetooth that offers a player: it pauses, resumes and skips through the
// speaker's keys.
export const phonePlayer = (now: NowPlaying | null | undefined): boolean =>
  now?.source === 'BLUETOOTH' && now.canSkip === true && !now.standby;

// An input: its name and what it is, or the track where a phone on Bluetooth names one.
function describeInput(
  now: NowPlaying | null,
  source: Exclude<Source, 'wifi'>,
  t: TranslateFn
): PlaybackView {
  const named = inputName(now, source);
  const phone = source === 'bluetooth' ? { name: now?.stationName, track: now?.track } : {};
  const title = phone.track || named || t(SOURCE_LABEL[source]);
  const player = phonePlayer(now);
  const paused = player && now?.playStatus === 'PAUSE_STATE';
  return {
    artwork: { kind: source === 'hdmi' ? 'tv' : source },
    title,
    detail: phone.track
      ? [now?.artist, now?.album].filter(Boolean).join(' · ')
      : phone.name || t(SOURCE_DESCRIPTION[source]),
    status: paused ? `${t('paused')} · ${title}` : title,
    live: false,
    paused,
    isSpotify: false,
    skips: player,
    source: '',
    transport: player ? transportOf({ spotify: true, paused }) : 'stop',
  };
}

// Whether this page plays and stops what plays: a station, or a phone's player on
// Bluetooth; another input plays from outside.
export const controllable = (view: PlaybackView): boolean =>
  view.artwork.kind === 'station' || (view.artwork.kind === 'bluetooth' && view.skips);

// A room's now-playing, turned into what every view of it shows, so the cards, the
// mini player and the now-playing screen can never disagree. `speaker` is the one whose
// proxy loads the artwork.
export function describePlayback(
  now: NowPlaying | null,
  t: TranslateFn,
  speaker?: string
): PlaybackView {
  const station = stationOf(now);
  const source = sourceOf(now);
  if (station) {
    return {
      artwork: {
        kind: 'station',
        src: logoURL({ logo: station.art, tuneInId: station.tuneInId }, speaker),
        initials: initials(station.title),
        color: stationColor(station.key),
      },
      title: station.title,
      detail: station.sub,
      status: station.paused ? `${t('paused')} · ${station.title}` : station.title,
      live: !station.paused,
      paused: station.paused,
      isSpotify: station.spotify,
      skips: station.skips,
      source: station.source,
      transport: transportOf(station),
    };
  }
  if (source !== 'wifi') return describeInput(now, source, t);
  const status = t(!now || now.standby ? 'standby' : 'silent');
  return {
    artwork: { kind: 'speaker' },
    title: status,
    detail: '',
    status,
    live: false,
    paused: false,
    isSpotify: false,
    skips: false,
    source: '',
    transport: 'play',
  };
}

// Brand names, not translated. Any other station source is internet radio, but a podcast,
// which is named in the page's language.
const SERVICE_NAME: Record<string, string> = {
  SPOTIFY: 'Spotify',
  AIRPLAY: 'AirPlay',
  UPNP: 'UPnP',
};
const radioSource = (source: string): boolean =>
  source !== 'PODCAST' && SERVICE_NAME[source] === undefined;

// The service a source is: of what plays, a preset, a recent item, an alarm or a scene.
// `other` is what any other source is called: internet radio, unless the caller has no name
// for it.
export function serviceName(source: string | undefined, t: TranslateFn, other = 'TuneIn'): string {
  if (source === 'PODCAST') return t('podSource');
  return SERVICE_NAME[source ?? ''] ?? (source === 'TUNEIN' ? 'TuneIn' : other);
}

// Which source a view is from, for the heading of the now-playing screen: the service
// of a station, the input, or "Standby".
export function sourceName(view: PlaybackView, t: TranslateFn): string {
  if (view.artwork.kind === 'station') return serviceName(view.source, t);
  if (view.artwork.kind === 'bluetooth') return t(SOURCE_LABEL.bluetooth);
  return view.artwork.kind === 'speaker' ? t('standby') : view.title;
}

// The small line under a title: "Artist · Album · Spotify", "Live · TuneIn",
// "Play from your device · Bluetooth". Nothing when nothing plays. Radio whose stream names no
// song says live, and paused radio says paused: its song is no longer current.
export function sourceLine(view: PlaybackView, t: TranslateFn): string {
  if (view.artwork.kind === 'speaker') return '';
  const radio = view.artwork.kind === 'station' && radioSource(view.source);
  const paused = view.artwork.kind === 'station' && !view.live;
  const tail = radio && paused ? t('paused') : view.detail || quietTail(radio, paused, t);
  return [tail, sourceName(view, t)].filter(Boolean).join(' · ');
}

// The same line on the now playing page, whose top bar already names the source.
export function detailLine(view: PlaybackView, t: TranslateFn): string {
  const pausedRadio = view.artwork.kind === 'station' && radioSource(view.source) && !view.live;
  return view.detail && !pausedRadio ? view.detail : sourceLine(view, t);
}

// Why a station, an episode or a Spotify preset did not start, in plain words, from the
// speaker's few words (internal/player failReason, cmd/soundtapd spotifyFailure); null while
// nothing failed.
export function failText(now: NowPlaying | null | undefined, t: TranslateFn): string | null {
  if (now?.failed !== true) return null;
  const reason = now.failReason ?? '';
  if (now.podcast) return t(failKey(reason));
  if (now.source === 'SPOTIFY') return t(spotifyFailKey(reason));
  if (reason.startsWith('DNS')) return t('failDNS');
  if (reason.startsWith('TLS')) return t('failTLS');
  if (reason === 'cannot connect') return t('failConnect');
  if (reason === 'no stream address') return t('failNoStream');
  if (reason === 'station sent no audio') return t('failNoAudio');
  return t('failOther');
}

// A Spotify preset that did not start: no account signed in, no session, or anything else.
function spotifyFailKey(reason: string): I18nKey {
  if (reason === 'not signed in') return 'spotifyPair';
  return reason === 'cannot connect' ? 'spotifyUnavailable' : 'spotifyFailed';
}

// The small line above the song on the now playing page: the station for radio, and for
// Spotify the playlist (when the speaker knows it) or else the album. Never the song itself:
// a speaker that knows no station name stands in the song for it, and a single's album is
// named after it.
export function eyebrowOf(now: NowPlaying | null | undefined, view: PlaybackView): string {
  const track = now?.track?.trim() ?? '';
  const named = view.isSpotify ? now?.stationName?.trim() : view.title;
  const candidates = view.isSpotify ? [named, now?.album?.trim()] : [named];
  return candidates.find((c) => c !== undefined && c !== '' && c !== track) ?? '';
}

// The picture of what plays, for blurring behind a bar or a sheet; none for an input.
export const artSrc = (view: PlaybackView): string | null =>
  view.artwork.kind === 'station' ? view.artwork.src : null;
