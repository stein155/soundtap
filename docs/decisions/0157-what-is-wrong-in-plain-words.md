# 0157. The speaker says what is wrong as checks the app words in plain language

Status: accepted — 2026-12-25

## Context

When a speaker misbehaves, what it knows about itself is spread over `GET /api/health` (its
warnings are English sentences for developers), the network in `GET /api/settings`, the clock,
the release list, the counters ([ADR 0127](0127-health-counters-and-alpha-pprof.md)) and the
support bundle. An owner who is not a developer reads none of these. They want to open one page
and read, in their own language, what is wrong and what to do about it.

## Decision

`GET /api/checks` returns a list of checks, each with an `id`, a `status` (`ok`, `warn` or
`fail`) and, when there is something to press, an `action`: `wifi` (open the Wi-Fi page),
`update` (open the Updates page), `restart` (`POST /api/reboot`) or `support` (the support
bundle). The failing come first, then the warnings, then the passing ones; a check that does not
apply to the speaker (Wi-Fi on Ethernet, a battery on a speaker without one, the clock and
updates off a flashed speaker) is left out.

The checks are read from what the speaker already knows and cost nothing new: the cached health
report, the link's signal, whether NTP set the clock, the release list `GET /api/releases`
already keeps for ten minutes (read from that cache only: never a fetch, and never a wait on one
in flight), whether `/mnt/nv` is the tmpfs, the media daemons supervise rests now after a crash
loop (it records each rest while it lasts), soundtapd's restarts this boot, and whether soundtapd
listed faults in itself. None of them plays, restarts or changes anything. The only things that do are the buttons, and `restart` and `support` also wait
for the press on the speaker ([ADR 0055](0055-household-token-and-windows.md)).

Only what the owner can act on is a check: test results, firewall details and counters an owner
cannot change stay in `GET /api/health`. The speaker sends ids, not sentences; the app words each
id with what to do, in all its languages, at the top of _Help and support_. A passing check is not
listed there: with nothing wrong the page says so in one line.

Alternatives that lost:

- Sentences from the speaker: the app's translations would stand beside English ones.
- Reading `/api/health` in the app: its warnings are free text for developers, and the app would
  have to guess what each means.
- A reconnect button for Wi-Fi: the speaker has no reconnect that keeps its network; the Wi-Fi
  page, where the owner picks the network again, is one tap away.
- A check that the leader of a group answers: that is a network probe on every open, and the Group
  page already shows a speaker that is gone.

## Consequences

A new problem the owner can act on is one more id here, a sentence in every language and a test
case. An app older than the speaker it asks does not know a new id: a new id that does not pass
shows as "SoundTap found a fault in itself", with the support bundle in place of its own button,
unless that line is already there. The app then never says that nothing is wrong when the
speaker says otherwise. An id is still added to the app in the same change. An older speaker answers 404, and the page then says
the speaker could not be checked.

## Code

- `app/internal/web/checks.go`: `decideChecks` (the rules), `Server.checkFacts` (the readings),
  `GET /api/checks`.
- `app/internal/update/update.go`: `CachedLatestCore`, the release list without a fetch.
- `app/internal/counters/counters.go`: `DaemonResting` and `Resting`, set by supervise.
- `app/frontend/src/components/organisms/settings/Checks/index.tsx`: the list on _Help and support_.
