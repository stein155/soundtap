# 0014. Spotify through the librespot session

Status: accepted — 2026-11-15

## Context

Spotify Connect runs through librespot. Browsing, search and presets in the SoundTap app need
Spotify metadata and a way to start playback. The public Web API refuses librespot's shared
client identity (HTTP 429), and a developer app would make every owner create a client id and
log in with OAuth. Spotify credentials must never reach the browser, logs or debug output.

## Decision

### The session is the only route to Spotify

- librespot is patched to serve a control API on loopback only (`127.0.0.1:4071`): status,
  playback control, search, and requests over the session it already holds (spclient, mercury).
- soundtapd is the only client of that API and serves `/api/spotify/*` to the web UI.
- Credentials stay in librespot's own store, `/mnt/nv/spotify/system/credentials.json`, mode
  0600. They never go to the browser, logs, debug endpoints, telemetry or support bundles.
- The owner never enters a Spotify username, password, client id, secret or token: pairing
  happens with Spotify Connect from the Spotify app.
- A network failure never deletes stored credentials; only an explicit "forget" does.

```mermaid
flowchart LR
  UI[Browser: React app] -- /api/spotify/* --> RD[soundtapd]
  RD -- 127.0.0.1:4071 --> LS[librespot]
  LS -- Spotify session --> SP[(Spotify)]
  APP[Spotify app] -- Connect --> LS
  LS -- PCM --> BUS[(source bus)]
```

### Search may stop working, and nothing else may depend on it

`GET /api/spotify/search` asks Spotify for songs, artists, albums and playlists with the
session's own login, on the host the library is read from. Spotify documents this for nobody and
promises nothing, so the search is built to fail alone:

- librespot sends each request once, for at most 8 s and 512 KiB. Its other requests wait out a
  rate limit and try ten times, which behind a search field is a storm of requests.
- soundtapd reads only the fields it shows, checks every URI, and drops what it does not know. An
  answer that no longer reads as results is `spotify_search_unavailable`, never half a list.
- After a search that failed for all four kinds, none goes out for 10 s; after Spotify said there
  were too many, even for one kind, for a minute. Nothing retries by itself.
- What someone types is in no log and no error.
- The page then says that Spotify is not answering searches and links to Spotify's own search.
  Browsing, presets and playback do not use the search.

### A track skip closes the sink before SoundTap flushes

librespot's ALSA backend keeps a partial period across gapless loads, so clearing only
SoundTap's queue on `loading` or `track_changed` (hooks on librespot's event thread) leaves old
PCM that can arrive with the new track. librespot therefore runs upstream's
`--disable-gapless --emit-sink-events`, with no further patch for this. Its
`sink temporarily_closed` callback runs on the player thread after ALSA has written and drained
its pending period, before the next track writes; the hook posts `flush_wait` to soundtapd's
loopback source API. The Mixer wakes its idle FIFO reader, discards the old bytes and
acknowledges before replying, so new PCM is admitted without a delayed drain eating its start.

The event-thread hook on `play_request_id_changed` classifies the boundary as `natural` or
`skip` from the preceding `end_of_track`; the sink hook waits up to one second for that answer.
A natural advance keeps its tail; a missing answer flushes. Reclaiming the source on
`sink running` does not flush again.

### A Spotify preset stores a Spotify URI and nothing else

A Spotify preset is `source="SPOTIFY" type="uri" location="spotify:<kind>:<id>"` (or
`spotify:collection` for Liked Songs), with a display name and artwork path.
`PUT /api/presets/{slot}` accepts it when `spotify.ParseURI` does. A preset key does not switch
the source itself: `speakerstate` hands the URI to its `OnSpotifyPreset` hook and soundtapd calls
`spotify.Client.Play` (a track as `uri`, anything else as `context`). librespot claims the
SPOTIFY source once audio starts, as when the Spotify page plays something. The physical key and
the IR remote do not go through the web layer, which is why playback starts from the hook.

Alternatives that lost:

- **The Web API with a developer app and OAuth.** More features, but it asks the owner for
  credentials and depends on a quota SoundTap does not own.
- **Another librespot player patch, or a replacement Spotify implementation, for the skip.**
  An upgrade burden the project declined. Snapcast's librespot adapter avoids the ALSA period
  with the pipe backend but needs a 44.1 kHz ingest path; go-librespot drops the old output
  before changing source, which is the ordering SoundTap takes through upstream's sink hooks.
- **A Spotify URI under the TUNEIN source.** It breaks every consumer that treats a TuneIn
  location as a station id.
- **Starting preset playback in the web handler.** The keypad and the remote would not work.

## Consequences

- Features are limited to what the session can reach, and Spotify can close any of it. A search
  that Spotify refuses leads the owner to Spotify's own app.
- A song from the search plays on its own, since no list surrounds it; an album, artist or playlist
  plays as a list.
- Spotify podcasts are read over the session too: a show and an episode from Mercury
  (`hm://metadata/4/show|episode/<id>`; spclient's `/metadata/4/` answers 502 for them), the
  followed shows from the collection service (`POST /collection/v2/paging`, set `show`), which
  the control API's `/shows` asks. An episode plays on its own, like a song from the search; a
  show is no context to play, and neither is a preset, alarm or scene item (`spotify.ParseURI`
  does not take them).
- librespot streams the file it plays into a temp file in the speaker's 32 MiB tmpfs, and in the
  last 30 seconds of a track the next one joins it there. A track of up to about five minutes
  fits whole; a longer track, or an episode of hundreds of MiB, does not: for a file over 12 MiB
  only a window around the read position is kept. 4 MiB ahead is fetched, and what was played,
  or what a seek left far ahead, is given back.
- SoundTap's librespot carries patches (control API, volume follow and more), so it is built from a
  pinned version and the patches are rebased on every upgrade.
- Natural track tails are complete, but gapless albums are not promised: upstream ALSA pads the
  last period when closing. Audio already handed to the DAC or Snapcast keeps its bounded
  downstream latency, so a skip is not instant silence. A failed acknowledgement is logged;
  upstream does not pass hook exit codes to playback.
- Presets stay credential-free: a URI is public. A preset press while Spotify is not connected logs
  a warning and leaves the speaker as it was.
- Spotify's "radio" (`spotify:station:…`) is not a URI its clients still expose; the UI offers
  the artist context instead.
- Holding a preset key stores the current Spotify URI only when `speakerstate` knows one; a
  phone's Connect session does not always tell SoundTap its playlist or album.
- The cloud-emulation mirror carries only TuneIn presets, so Spotify presets are not mirrored.
- Hardware validation is the **Spotify** row of [the hardware checklist](../hardware/hardware-test.md),
  on each model and in multiroom; offline tests cover ordering and samples only.

## Code

- `os/package/soundtap-librespot`: the pinned librespot and its patches (control API in
  `os/package/soundtap-librespot/0003-soundtap-control-api.patch`, search in
  `os/package/soundtap-librespot/0013-soundtap-search.patch`, the followed shows in
  `os/package/soundtap-librespot/0014-soundtap-followed-shows.patch`, the window for long files in
  `os/package/soundtap-librespot/0015-window-long-audio-files.patch`).
- `app/internal/spotify`: the client of the control API (`spotify.CtlAddr`, `spotify.Client.Play`,
  `spotify.ParseURI`); `spotify.Client.Search` and the reader of its answers in
  `app/internal/spotify/searchanswer.go`; podcasts in `app/internal/spotify/podcasts.go`.
- `app/cmd/soundtapd/procs.go`: librespot's environment, with `SOUNDTAP_SPOTIFY_BOUNDARY=1`.
- `os/overlay/opt/soundtap/spotify-source.sh`: the sink-event hook that posts `flush_wait`;
  `web.Server.setSource` (`app/internal/web/sources.go`) answers it.
- `speakerstate.Speaker.OnSpotifyPreset` and
  `app/cmd/soundtapd/spotify_preset.go:wireSpotifyPresets`: a preset key starts playback.
