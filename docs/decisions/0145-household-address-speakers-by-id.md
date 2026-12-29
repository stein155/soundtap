# 0145. `soundtap.local` is the household's: every speaker is addressed by its id

Status: accepted — 2026-12-24

## Context

Every speaker competes for `soundtap.local`, and the winner serves the page for the whole
household ([ADR 0043](0043-mdns-through-avahi.md)). Which one wins changes when a speaker
restarts or leaves. The page and the API treated the winner as special all the same: its routes
had no id in them (`/api/now`), it came first in every list, and choosing it was stored as "no
choice". So the speaker a browser used last was forgotten when the name moved, a script written
against `soundtap.local/api/now` read another speaker after a restart, and the API reference
described "the speaker" without saying which.

## Decision

**A route about one speaker names it.** `/api/devices/{device}/…` is the documented form of
every such route, with the id `GET /api/devices` lists. A speaker takes a request for its own id
itself and passes any other on. `/api/devices/{id}/api/…`, the form before this, stays accepted,
and is what the page and the apps send, because the speaker they reach may run an older release.
Household routes (`/api/devices`, `/api/household/events`, `/api/stock`, the radio search) carry
no id.

**Routes without an id** are how speakers talk to each other, each at its own address, and stay.
Through `soundtap.local` they keep working too: there they answer for whichever speaker is behind
the name at that moment. They are not in the reference; a script that must reach one particular
speaker uses `/api/devices/{device}/…`.

**No speaker is preferred.** The page lists speakers by name and remembers the one chosen last,
by id, per browser or app. While that one is offline another stands in without replacing the
choice. A first visit opens on a speaker that plays, else the first by name. Widgets and settings
that are the household's follow the same rule. `self` in `GET /api/devices` still marks the
speaker that answered; it decides nothing on the page.

**The reference is Scalar**, at `/api/docs` with `/docs` as the address to type. It draws
`openapi.json`, takes the speaker from a list of names and sends real requests. The build packs
Scalar's one-file script, gzipped (1.4 MB), and the speaker serves it as it is; telemetry, web
fonts, the request proxy and links to Scalar's services are off, so nothing leaves the network.

Alternatives that lost: a redirect from `soundtap.local` to the speaker's own address (a page per
speaker, and a `.local` name per speaker that Android resolves badly); an elected master that
keeps the name (one speaker the others depend on); storing the last used speaker on the speakers
(it is a viewer's choice, and two people in two rooms would take it from each other). For the
reference: the page SoundTap had (no way to try a request, hard to read); Swagger UI (a third of
the size, but one long list without the household and speaker sections); RapiDoc (a seventh of
the size, with the sections, but plainer, and it shows a request to copy only after sending it);
loading any of them from a CDN (no page without internet).

## Consequences

- A script keeps working when `soundtap.local` moves, as long as it uses ids.
- The page needs the device list before it can send its first request about a speaker; on a first
  visit it waits up to two seconds to learn what plays.
- A SoundTouch 300 or Wireless Link on a release before this one, whose serial number cannot be
  read, does not answer to its own id. Its own page works; an app connected through it reaches the
  other speakers but not that one until it is updated.
- Do not add a route about one speaker to the reference without `{device}`:
  `TestOnlyHouseholdRoutesNameNoSpeaker` refuses it.

## Code

- `app/internal/web/deviceproxy.go`: `deviceProxy`; `app/internal/web/respond.go`: `peerRoute`,
  the short and the long form.
- `app/internal/web/about.go`: `isSelf`, a speaker's own id.
- `app/internal/web/docs.go`, `app/internal/web/docs.html`: the reference;
  `app/frontend/scripts/docs-bundle.mjs` packs Scalar.
- `app/frontend/src/hooks/useSelectedRoom.ts`: `useChosenRoom`; `app/frontend/src/hooks/rooms/household.ts`:
  `speakerArg`.
- `app/frontend/src/native/widget/view.ts`: `usualSpeaker`.
