# 0158. A speaker checks itself once after an update, read-only, and tells the owner plainly

Status: accepted — 2026-12-25

## Context

After an update the owner finds out by chance that something no longer works: Spotify Connect is
gone, the speaker left its group, the alarms wait for a clock that never set. The update path
itself only guards against a speaker that does not start (ADR 0010): U-Boot counts the boots,
and soundtapd confirms the new slot once it has run a minute and answers `/api/version`. A
speaker that starts but has lost a part passes that gate and keeps the new version, which is
right, since rolling back over a missing AirPlay would be worse than telling the owner.

The checks of "what is wrong" (on the branch `wip/whats-wrong`, not on `main` yet) answer the
owner's question at any time. This one answers a narrower question once: did this update leave
everything working?

## Decision

About three minutes after soundtapd starts on firmware, and only once its boot confirmation has
been tried and held (`BootConfirmed`), soundtapd runs a short self-test when the running version
differs from the one in `selftest.json`. It reads and changes nothing: no sound, no reboot, no
setting written, no daemon restarted. Each check is `ok` or `fail`, in a fixed order with the
failures first:

- `soundtapd`: soundtapd itself did not start again in this boot.
- `audio`: the mixer's bytes to the sink move (awake, the mixer writes silence too); left out
  while its pump rests after 30 s idle in standby, when nothing moves by design.
- `wifi`: the speaker has a network link; left out on a cable.
- `spotify`, `airplay`, `multiroom`: their daemons run now and restarted fewer than three times;
  Spotify only when it is switched on, the multiroom daemons only when they run.
- `bluetooth`: the adapter is there, on a model with Bluetooth whose adapter is there now or was
  checked at the last self-test.
- `clock`: the clock is set from the network.
- `settings`: settings, presets and the other stores were read without error.
- `group`: a follower still follows the leader it followed when soundtapd started. A leader is
  not checked: its followers are theirs to report.

A check that does not apply is left out rather than shown as `ok`. Each read that can wait has
its own five-second bound. Nothing is kept when the self-test is stopped halfway (a reboot, the
power key), or when the speaker is on its own setup network (a first install from USB, Wi-Fi not
set up yet): the next boot runs it then. A daemon whose binary or system user is missing counts
as down, so an update that lost one shows. A factory reset removes the result. The result is
kept in `selftest.json` with the version, served by `GET /api/selftest` and written into the
support bundle. The speaker page shows it once: "Update to X: all OK", or what failed with one
plain line each on what to do. OK sends `POST /api/selftest/seen`, so another phone does not
show it again.

To know whether a daemon runs now rather than whether it crash-loops, `supervise` records each
daemon as up when it starts and down when it exits (`counters.DaemonUp`).

The rollback rules and boot marking stay as they are. The self-test runs after the confirmation
and never feeds it: a change there touches the init and update path and needs its own review.

When those checks land, the two join: the self-test's `check` shape (id, status) is the same,
its facts come from `checkFacts`, its shared ids (`wifi`, `clock`, `spotify`, `airplay`,
`multiroom`) take their wording and actions, and it keeps only the update-only ids (`soundtapd`,
`settings`, `group`).

Lost: a self-test that plays a tone (the owner hears nothing unasked); one that rolls back on a
failure (a part missing is not a speaker that does not start, and a rollback loses the fixes);
one that runs at every boot (the owner asked about updates, and a notice at each power cut is
noise).

## Consequences

- An update that broke a part is reported the first time the owner opens the speaker, and kept
  in the support bundle for a bug report.
- Three minutes is a guess at the time Wi-Fi, the clock and the daemons need; a slow network may
  show a `wifi` or `clock` failure that clears soon after. The line says what to check, not that
  the update failed.
- A follower whose leader leaves the group in those three minutes shows `group` failing.
- A speaker that rolled back is not reported here: its running version is the old one, which
  already has a result. Reporting a rollback is left for later.
- Do not let the self-test change state or feed the boot confirmation without a separate review.

## Code

- `app/internal/web/selftest.go`: `decideSelfTest`, `selfTestFacts`, `RunSelfTest`,
  `getSelfTest`, `selfTestSeen`, `writeDebugSelfTest`.
- `app/cmd/soundtapd/selftest.go`: `selfTestAfterUpdate`, started from `serveUntilDone`.
- `app/internal/counters/counters.go`: `DaemonUp`, `DaemonGone`, `DaemonsUp`;
  `app/internal/supervise/supervise.go` sets them.
- `app/frontend/src/components/organisms/settings/SelfTest/index.tsx`: `SelfTestNotice`.
