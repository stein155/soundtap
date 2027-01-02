# 0160. Spotify through Soloist, Spotify's own player

Status: proposed — 2027-01-02

## Context

Since [ADR 0014](0014-spotify-through-librespot.md) Spotify runs through librespot, an
open-source player. Spotify refuses the music to it for some accounts, mostly newer ones: the
speaker connects and nothing plays. Spotify now offers Soloist, its own player for devices like
these. Each owner creates one personal key for it, and a Soloist build stops working 90 days
after it was made, so a speaker has to keep it up to date.

Soloist only plays. Its control API, a WebSocket on loopback, starts an address (a track, an
album or a playlist), skips, seeks, pauses, sets shuffle and volume, and reports what plays and
from which album or playlist. It has no search, no catalogue and no library: no artist or album
pages, no lists of the owner's playlists, followed artists or shows, and no Liked Songs button.
librespot gave SoundTap those through the session it held.

## Decision

SoundTap plays Spotify through Soloist only. librespot goes, also as a source for search and
lists, so a speaker has one Spotify program and an owner one link with Spotify.

- The app keeps playing, pause, next, previous, seek, shuffle, volume, now playing and Spotify on
  a preset or in a scene. Presets and scenes store a Spotify address, which Soloist starts as it
  is, so those saved with 1.0.0 keep working.
- The app's Spotify search, artist, album, playlist and podcast screens go, and with them what
  only led there or needed the library: the heart in now playing, the repeat button for Spotify
  (its place stays empty so the controls do not move; UPnP keeps repeat), the Spotify card on the
  home page and the Spotify row in the drawer, and the Spotify choice when picking an alarm or
  preset sound. Presets, scenes, alarms and recent entries that hold a Spotify address still play.
- The HTTP routes behind them stay, because [ADR 0108](0108-http-api-compatibility-for-1-0.md)
  binds the API from 1.0.0 on and a household can run a 1.0.0 app or speaker beside a newer one.
  They are marked deprecated in `openapi.json` and answer without Spotify:
  `GET /api/spotify/search` answers 503 `spotify_search_unavailable`, the code it already had;
  the lists and pages, `POST /api/spotify/liked` and `POST /api/spotify/repeat` answer 503
  `spotify_browse_unavailable`; `GET /api/spotify/liked` answers `available` false, so an older
  app hides its button; `GET /api/spotify/player` keeps its `repeat` field at `off`. The API
  level stays 1. A later release removes the routes and raises the level, after the deprecation
  window ADR 0108 sets.
- The code behind those routes (search, catalogue, playlists, podcasts over the librespot session)
  is removed, not kept for the deprecated routes.

Lost: keeping librespot for search and lists beside Soloist, which means two Spotify programs on a
speaker with little memory and two links per owner; Spotify's public Web API, which needs every
owner to sign in a second time with a developer app of their own; removing the routes at once,
against ADR 0108.

## Consequences

- Owners browse Spotify in the Spotify app and pick the speaker there, or start a preset.
- Each owner sets up their personal key once, and each speaker keeps its Soloist build current.
- The deprecated routes must not grow new behaviour; they go with the next API level.

## Code

- `app/internal/web/spotify.go`: `spotifyRoutes`, `spotifyGone`.
- `app/internal/web/openapi.json`: the deprecated routes.
