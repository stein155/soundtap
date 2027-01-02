// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Shared domain types for the SoundTap UI. The API client (api.ts) produces these;
// hooks and components consume them. Kept in one place so the shapes stay in sync.
// What soundtapd answers comes from api/schema.d.ts, generated from
// app/internal/web/openapi.json (`npm run api-types`); Go tests hold that file to the
// handlers. Change a response there, regenerate, and the compiler finds every reader here.
import type { components } from './api/schema';

type Schemas = components['schemas'];

// Normalised now-playing. `standby` true means idle/off; the other fields are
// only populated when not in standby (kept optional so callers can read them
// without narrowing, matching the original loose JS access).
export interface NowPlaying {
  standby: boolean;
  source?: string;
  stationName?: string;
  track?: string;
  artist?: string;
  album?: string;
  playStatus?: string;
  art?: string;
  tuneInId?: string | null;
  canSkip?: boolean; // next and previous work through the transport keys
  podcast?: { feed: string; episode: string } | undefined; // the episode that plays
  failed?: boolean; // this selection ended without ever playing
  failReason?: string; // why a failed selection failed, in a few words
  alarm?: boolean; // what plays is what this speaker's ringing alarm started, or its tone
}

// One recently-played entry. location is empty for non-replayable sources
// (Spotify, AirPlay, Bluetooth).
export type RecentEntry = Schemas['RecentEntry'];

// What saving a favorite sends to the speaker.
export type FavoriteEntry = Schemas['Favorite'];

// One entry of GET /api/presets, before getPresets normalises it into a Preset.
export type ApiPreset = Schemas['Preset'];

// One preset slot (1..6), or null for an empty slot.
export interface Preset {
  slot: number;
  source?: string;
  name: string;
  tuneInId: string | null;
  location: string;
  logo: string;
}

// A drill-down category in the TuneIn browse tree (genre, region, …).
export interface BrowseCategory {
  title: string;
  path: string; // proxy-relative path to fetch its contents (/Browse.ashx?...)
}

// One level of the browse tree: sub-categories and/or stations.
export interface BrowseResult {
  // TuneIn's "more stations" page for this level, shown as a load-more row.
  more?: BrowseCategory | undefined;
  categories: BrowseCategory[];
  stations: Station[];
}

// A TuneIn search result / catalog station.
export interface Station {
  tuneInId: string;
  name: string;
  tagline: string;
  genre: string;
  country: string;
  logo: string;
}

// Derived playback state the UI renders (see useSpeaker).
export type PlayerStatus = 'idle' | 'starting' | 'buffering' | 'playing' | 'paused';

export interface PlayerStation {
  name: string;
  art: string;
  tuneInId: string | null;
  track: string;
  artist: string;
  // The episode it is, of a podcast.
  podcast?: NowPlaying['podcast'];
  // The speaker's source (SPOTIFY, TUNEIN, ...) once now-playing reports one.
  source?: string | undefined;
}

export interface Player {
  status: PlayerStatus;
  station: PlayerStation | null;
}

// A tap target passed to playOptimistic: a preset or a search result.
export interface PlayTarget {
  name: string;
  tuneInId?: string | null;
  logo?: string | undefined;
  // The song asked for, when the target is one out of a list: the list's name alone does not
  // say that the speaker has reached it.
  track?: string | undefined;
  artist?: string | undefined;
  // Its source, as the speaker will name it.
  source?: string | undefined;
  // An episode by its show's feed and its own id; the id is empty while the speaker picks it.
  podcast?: NowPlaying['podcast'];
}

export type BassCaps = Schemas['BassCaps'];

// The paired bass module and rears of a soundbar (SoundTouch 300).
export type Soundbar = Schemas['Soundbar'];

// One soundbar tone level with the range the soundbar allows.
export type ToneControl = Schemas['ToneControl'];

// A soundbar's tone and speaker levels.
export type Tone = Schemas['Tone'];

export type NetworkInfo = Schemas['NetworkInfo'];

// One speaker's Spotify setup (GET /api/spotify/setup); it never carries the key.
export type SpotifySetup = Schemas['SpotifySetup'];

// The question an untested model asks its owner (ADR 0146).
export type Trial = Schemas['Trial'];

// DisplayConfig is the ST20 standby screen; its timezone is the browser's.
export type DisplayConfig = Schemas['Display'];

export type MqttConfig = Schemas['Settings']['mqtt'];

// The wake-up alarm: at `time` (24h) it plays preset `slot`. The time is read in the
// standby clock's zone, else in `timezone`: the zone of the browser that saved it.
export type AlarmConfig = Schemas['Alarm'];

// One of a speaker's alarms: a time, the days it goes off, and a preset (slot) or an item.
export type WakeAlarm = Schemas['WakeAlarm'];
export type AlarmItem = Schemas['AlarmItem'];

// What plays, on which speakers and how loud, started together; and what became of each of
// those speakers when it was started.
export type Scene = Schemas['Scene'];
export type SceneStart = Schemas['SceneStart'];

// The receivers other apps play through, switched for the whole household.
export type IntegrationsPrefs = Schemas['Settings']['integrations'];

// GET /api/settings: name, model, bass and network are absent when the speaker could not
// be asked, soundbar on a speaker that is not one.
export type Settings = Schemas['Settings'];

// A crash on the speaker written up as a GitHub issue the owner opens and submits: the
// exact title and body the link carries, redacted on the speaker (ADR 0126).
export type CrashReport = Schemas['CrashReport'];

// One line of what is wrong with a speaker (ADR 0157): its id, which the app words, and the
// button it offers, if any.
export type Check = Schemas['Check'];

export type WifiNetwork = Schemas['WifiNetwork'];

// A speaker this one found on the network. /api/devices has always known about the other
// speakers; until the multiroom section listed them there was nowhere to see them. These
// are the fields of one that the UI keeps.
export type SpeakerDevice = Pick<
  Schemas['Device'],
  'id' | 'name' | 'ip' | 'model' | 'online' | 'self'
>;

export type MultiroomClient = Schemas['MultiroomClient'];

export type VersionInfo = Schemas['Version'];

export type FirmwareReport = Schemas['FirmwareReport'];

export type ReleaseRef = Schemas['ReleaseRef'];

export type Releases = Schemas['Releases'];

// What went wrong, for the UI to say in its own language (ADR 0091). A speaker on an older
// build sends no code, and a newer one may send a code this page does not know yet.
export type ApiErrorCode = Schemas['Error']['code'];

// Which part of a refused settings change was wrong (PUT /api/settings only).
export type ApiErrorReason = NonNullable<Schemas['Error']['reason']>;

// send()/getJSON() reject with an Error carrying the HTTP status, the speaker's code and,
// for a refused setting, its reason.
export interface ApiError extends Error {
  status?: number;
  code?: string;
  reason?: string;
}

// UPnP ContentDirectory discovery — /api/upnp/servers and /api/upnp/browse.
export type UPnPServer = Schemas['UPnPServer'];

export type UPnPItem = Schemas['UPnPItem'];

// The household's podcasts: the shows followed and how far their episodes are.
export type Podcasts = Schemas['Podcasts'];
export type PodcastShow = Schemas['PodcastShow'];
export type PodcastProgress = Schemas['PodcastProgress'];
// A show with its newest episodes, newest first.
export type Podcast = Schemas['Podcast'];
export type Episode = Schemas['Episode'];
export type NewEpisode = Schemas['NewEpisode'];
// What a preset or an alarm starts of a show: the newest not heard, where it was left, or
// always the newest.
export type PodcastPick = 'new' | 'resume' | 'latest';
