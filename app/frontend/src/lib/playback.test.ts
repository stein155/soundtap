// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import { beforeAll, describe, it, expect } from 'vitest';
import { loadLanguage, makeT } from './i18n';
import { likedName, normalizeNowPlaying } from './api/playback';
import { playingEntry } from './favorites';
import type { NowPlaying } from './types';
import { must } from '../test/must';
import {
  failText,
  describePlayback,
  artSrc,
  detailLine,
  eyebrowOf,
  sourceLine,
  sourceName,
  type PlaybackView,
} from './playback';

const t = makeT('en');
const view = (patch: Partial<PlaybackView>): PlaybackView => ({
  artwork: { kind: 'station', src: 'logo.png', initials: 'J', color: '#000' },
  title: 'Jazz',
  detail: '',
  status: '',
  live: true,
  paused: false,
  isSpotify: false,
  skips: false,
  source: 'TUNEIN',
  transport: 'stop',
  ...patch,
});

describe('sourceName', () => {
  it('names the service of a station, the input, or standby', () => {
    expect(sourceName(view({}), t)).toBe('TuneIn');
    expect(sourceName(view({ isSpotify: true, source: 'SPOTIFY' }), t)).toBe('Spotify');
    expect(sourceName(view({ artwork: { kind: 'bluetooth' }, title: 'Bluetooth' }), t)).toBe(
      'Bluetooth'
    );
    expect(sourceName(view({ artwork: { kind: 'speaker' } }), t)).toBe('Standby');
  });
});

describe('a podcast in another language', () => {
  beforeAll(async () => loadLanguage('ru'));

  it('is named in the page’s language, and is no radio', () => {
    const ru = makeT('ru');
    const episode = view({ source: 'PODCAST', live: false, detail: 'De Ochtend' });
    expect(sourceName(episode, ru)).toBe('Подкаст');
    expect(sourceLine(episode, ru)).toBe('De Ochtend · Подкаст');
    expect(detailLine(view({ source: 'PODCAST' }), ru)).toBe('Подкаст');
  });
});

describe('sourceLine', () => {
  it('says live for a running station and paused for a stopped one', () => {
    expect(sourceLine(view({}), t)).toBe('Live · TuneIn');
    expect(sourceLine(view({ live: false }), t)).toBe('Paused · TuneIn');
  });

  it('prefers the detail, and has nothing for a speaker at rest', () => {
    expect(
      sourceLine(view({ isSpotify: true, source: 'SPOTIFY', detail: 'Artist · Album' }), t)
    ).toBe('Artist · Album · Spotify');
    expect(sourceLine(view({ artwork: { kind: 'speaker' } }), t)).toBe('');
  });
});

describe('detailLine', () => {
  it('leaves the source to the top bar when there is something to say', () => {
    const spotify = { isSpotify: true, source: 'SPOTIFY', detail: 'Artist · Album' };
    expect(detailLine(view(spotify), t)).toBe('Artist · Album');
    expect(detailLine(view({ detail: 'Song' }), t)).toBe('Song');
    expect(detailLine(view({}), t)).toBe('Live · TuneIn');
  });

  it('does not show the song of a paused station', () => {
    expect(detailLine(view({ detail: 'Song', live: false }), t)).toBe('Paused · TuneIn');
  });
});

describe('artSrc', () => {
  it('is the station picture, and nothing for an input', () => {
    expect(artSrc(view({}))).toBe('logo.png');
    expect(artSrc(view({ artwork: { kind: 'bluetooth' } }))).toBeNull();
  });
});

describe('idle playback status', () => {
  it('distinguishes standby from a speaker that is on and silent', () => {
    expect(describePlayback({ standby: true }, t).status).toBe('Standby');
    expect(describePlayback({ standby: false }, t).status).toBe('Silent');
  });
});

describe('a phone on Bluetooth', () => {
  const now: NowPlaying = {
    standby: false,
    source: 'BLUETOOTH',
    track: 'Song',
    artist: 'Band',
    album: 'Record',
  };

  it('shows its track under the name of the source', () => {
    const v = describePlayback(now, t, '');
    expect(v.title).toBe('Song');
    expect(v.detail).toBe('Band · Record');
    expect(v.artwork.kind).toBe('bluetooth');
    expect(sourceName(v, t)).toBe('Bluetooth');
  });

  it('says what the input is while the phone names nothing', () => {
    const v = describePlayback({ standby: false, source: 'BLUETOOTH', track: '' }, t, '');
    expect(v.title).toBe('Bluetooth');
    expect(v.detail).not.toBe('');
  });

  it('only stops without a player on the phone', () => {
    const v = describePlayback(now, t, '');
    expect(v.skips).toBe(false);
    expect(v.transport).toBe('stop');
  });

  it('pauses, resumes and skips when the phone offers a player', () => {
    const playing = describePlayback({ ...now, canSkip: true, playStatus: 'PLAY_STATE' }, t, '');
    expect(playing.skips).toBe(true);
    expect(playing.transport).toBe('pause');
    const paused = describePlayback({ ...now, canSkip: true, playStatus: 'PAUSE_STATE' }, t, '');
    expect(paused.transport).toBe('resume');
  });

  // As a paused Spotify track does, so a card or a bar never reads as playing.
  it('says the phone is paused', () => {
    const playing = describePlayback({ ...now, canSkip: true, playStatus: 'PLAY_STATE' }, t, '');
    expect(playing.status).toBe('Song');
    const paused = describePlayback({ ...now, canSkip: true, playStatus: 'PAUSE_STATE' }, t, '');
    expect(paused.title).toBe('Song');
    expect(paused.status).toBe('Paused · Song');
  });

  it('offers no player controls on another input', () => {
    const v = describePlayback({ standby: false, source: 'AUX', canSkip: true }, t, '');
    expect(v.skips).toBe(false);
    expect(v.transport).toBe('stop');
  });
});

describe('a connected phone with nothing playing', () => {
  it('is named under the source', () => {
    const v = describePlayback(
      { standby: false, source: 'BLUETOOTH', track: '', stationName: 'Anna' },
      t,
      ''
    );
    expect(v.title).toBe('Bluetooth');
    expect(v.detail).toBe('Anna');
  });
});

describe('describePlayback source matrix', () => {
  const cases: [string, string, boolean][] = [
    ['AIRPLAY', 'AirPlay', false],
    ['UPNP', 'UPnP', false],
    ['TUNEIN', 'TuneIn', true],
    ['SPOTIFY', 'Spotify', false],
  ];
  it.each(cases)(
    '%s is labelled %s; its song when known, Live for radio without one',
    (source, name, radio) => {
      const now = { source, standby: false, stationName: 'Name', playStatus: 'PLAY_STATE' };
      const v = describePlayback(now, t, '');
      expect(sourceName(v, t)).toBe(name);
      expect(sourceLine(v, t)).toBe(radio ? `Live · ${name}` : name);
      const withTrack = describePlayback({ ...now, track: 'A track', artist: 'An artist' }, t, '');
      expect(sourceName(withTrack, t)).toBe(name);
      expect(sourceLine(withTrack, t)).toBe(
        source === 'SPOTIFY' ? `An artist · ${name}` : `An artist · A track · ${name}`
      );
    }
  );
});

describe('describePlayback album', () => {
  it('names the album after the artist', () => {
    const now = {
      standby: false,
      source: 'UPNP',
      stationName: 'Song',
      artist: 'Band',
      album: 'Record',
    };
    expect(describePlayback(now, t).detail).toBe('Band · Record');
  });
});

describe('eyebrowOf', () => {
  const play = (now: Partial<NowPlaying>) => {
    const full: NowPlaying = { standby: false, playStatus: 'PLAY_STATE', ...now };
    return eyebrowOf(full, describePlayback(full, t, ''));
  };

  it('names the playlist above a Spotify song', () => {
    expect(
      play({ source: 'SPOTIFY', stationName: 'Road trip', track: 'Song', album: 'Album' })
    ).toBe('Road trip');
  });

  it('falls back to the album when Spotify names no playlist, not the song again', () => {
    expect(play({ source: 'SPOTIFY', stationName: 'Song', track: 'Song', album: 'Album' })).toBe(
      'Album'
    );
  });

  it('is empty when nothing but the song is known', () => {
    expect(play({ source: 'SPOTIFY', stationName: 'Song', track: 'Song' })).toBe('');
    expect(play({ source: 'AIRPLAY', stationName: 'Song', track: 'Song' })).toBe('');
  });

  it('keeps the station above a radio song', () => {
    expect(play({ source: 'TUNEIN', stationName: 'Jazz FM', track: 'Song' })).toBe('Jazz FM');
  });

  it('names Liked Songs above a song the speaker reports as it does', () => {
    const now = normalizeNowPlaying({
      source: 'SPOTIFY',
      track: 'Mama',
      artist: 'Jonas Blue',
      album: 'Blue',
      station: 'Nummers die je leuk vindt',
      stationId: 'spotify:collection',
      playStatus: 'PLAY_STATE',
    });
    expect(eyebrowOf(now, describePlayback(now, t, ''))).toBe(likedName('spotify:collection', ''));
  });

  it('shows nothing for a single from a playlist whose name is not known', () => {
    const now = normalizeNowPlaying({
      source: 'SPOTIFY',
      track: 'No Feelings on the Floor',
      artist: 'The Hitmen',
      album: 'No Feelings on the Floor',
      station: '',
      stationId: 'spotify:playlist:0000000000000000000000',
    });
    expect(eyebrowOf(now, describePlayback(now, t, ''))).toBe('');
  });
});

describe('AirPlay cover', () => {
  const airplay = normalizeNowPlaying({
    source: 'AIRPLAY',
    track: 'Song',
    artist: 'Band',
    art: '/api/airplay/art?v=abc123',
    playStatus: 'PLAY_STATE',
  });

  it("loads the cover from this speaker's own address", () => {
    expect(artSrc(describePlayback(airplay, t))).toBe('/api/airplay/art?v=abc123');
  });

  it("loads another room's cover through the speaker that plays it", () => {
    expect(artSrc(describePlayback(airplay, t, 'kitchen'))).toBe(
      '/api/devices/kitchen/api/airplay/art?v=abc123'
    );
  });
});

describe('failText', () => {
  it('says in plain words why a station did not start', () => {
    const failed = (reason: string): NowPlaying => ({
      standby: false,
      failed: true,
      failReason: reason,
    });
    expect(failText(failed('cannot connect'), t)).toBe('No connection with the station.');
    expect(failText(failed('DNS lookup failed'), t)).toBe('The station cannot be found.');
    expect(failText(failed("TLS failed, check the speaker's clock"), t)).toMatch(/clock/u);
    expect(failText(failed('decoder stopped'), t)).toBe('The station did not start.');
    expect(failText({ standby: false, failed: false }, t)).toBeNull();
  });

  it('says why a Spotify preset did not start', () => {
    const spotify = (reason: string): NowPlaying => ({
      standby: false,
      source: 'SPOTIFY',
      failed: true,
      failReason: reason,
    });
    expect(failText(spotify('not signed in'), t)).toMatch(/Spotify app/u);
    expect(failText(spotify('cannot connect'), t)).toBe(
      'Spotify is not running on this speaker right now.'
    );
    expect(failText(spotify('did not start'), t)).toBe('Spotify couldn’t play that.');
  });

  it('reads the reason only from a failed selection', () => {
    const now = normalizeNowPlaying({
      source: 'TUNEIN',
      failed: true,
      failReason: 'cannot connect',
    });
    expect(now?.failReason).toBe('cannot connect');
    expect(normalizeNowPlaying({ source: 'TUNEIN', failReason: 'x' })?.failReason).toBeUndefined();
  });
});

describe('a song from a media server', () => {
  const now = normalizeNowPlaying({
    source: 'UPNP',
    playStatus: 'PLAY_STATE',
    station: 'Song',
    track: 'Song',
    stationId: 'http://192.168.1.10:8200/MediaItems/22.mp3',
  });

  // Its file's address names no station: held onto a preset or added as the favorite, it
  // went in as a radio station of that address, which played the song over and over.
  it('is no station the page can store', () => {
    expect(now?.tuneInId).toBeNull();
  });
});

describe('a podcast', () => {
  const now = normalizeNowPlaying({
    source: 'UPNP',
    playStatus: 'PLAY_STATE',
    station: 'De Ochtend',
    track: 'Kerst komt eraan',
    artist: 'De Ochtend',
    stationId: 'https://pod.example/2.mp3',
    podcast: { feed: 'https://pod.example/feed', episode: 'e2' },
  });

  it('leads with the episode, and pauses and skips', () => {
    const v = describePlayback(must(now), t, '');
    expect(v.title).toBe('Kerst komt eraan');
    expect(v.detail).toBe('De Ochtend');
    expect(v.source).toBe('PODCAST');
    expect(v.transport).toBe('pause');
    expect(v.skips).toBe(true);
    expect(sourceName(v, t)).toBe('Podcast');
  });

  it('is no station, though the speaker names its file as one', () => {
    expect(now?.tuneInId).toBeNull();
    const station = { name: 'De Ochtend', art: '', track: '', artist: '', tuneInId: 'x' };
    expect(playingEntry({ ...station, podcast: { feed: 'f', episode: 'e2' } })).toBeNull();
    expect(playingEntry(station)).not.toBeNull();
  });

  it('says why it did not start in its own words', () => {
    const why = (failReason: string) =>
      failText(must(now && { ...now, failed: true, failReason }), t);
    expect(why('DNS lookup failed')).toBe(t('podFailAway'));
    expect(why('cannot connect')).toBe(t('podFailAway'));
    expect(why('no stream address')).toBe(t('podFailGone'));
    expect(why('TLS error')).toBe(t('failTLS'));
    expect(why('HTTP 500')).toBe(t('podFailOther'));
  });

  it('is no podcast without a feed', () => {
    expect(normalizeNowPlaying({ source: 'UPNP', podcast: {} })?.podcast).toBeUndefined();
  });
});
