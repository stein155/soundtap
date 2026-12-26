# 0158. A speaker checks itself once after an update, read-only, and keeps what it found

Status: accepted — 2026-12-25 (amended 2026-12-26: the app shows no notice of it)

## Context

After an update the owner finds out by chance that something no longer works: Spotify Connect is
gone, the speaker left its group, the alarms wait for a clock that never set. The update path
itself only guards against a speaker that does not start (ADR 0010): U-Boot counts the boots,
and soundtapd confirms the new slot once it has run a minute and answers `/api/version`. A
speaker that starts but has lost a part passes that gate and keeps the new version, which is
right, since rolling back over a missing AirPlay would be worse than telling the owner.

The checks of what is wrong (ADR 0157, `GET /api/checks`) answer the owner's question at any
time. This one answers a narrower question once: did this update leave everything working?

## Decision

About three minutes after soundtapd starts on firmware, and only once its boot confirmation has
been tried and held (`BootConfirmed`), soundtapd runs a short self-test when the running version
differs from the one in `selftest.json`. It reads and changes nothing: no sound, no reboot, no
setting written, no daemon restarted. Each check is `ok` or `fail`, in a fixed order with the
failures first:

- `restarts`: soundtapd itself did not start again in this boot (ADR 0157 warns at two; here one
  fails).
- `amp`: the amplifier reports no fault.
- `audio`: the mixer's bytes to the sink move (awake, the mixer writes silence too); left out
  while its pump rests after 30 s idle in standby, when nothing moves by design.
- `network`: the speaker has a network link; left out on a cable.
- `spotify`, `airplay`, `multiroom`: their daemons run now, restarted fewer than three times and
  do not rest after a crash loop; Spotify only when it is switched on and its control API
  answers, the multiroom daemons only when they run.
- `bluetooth`: the adapter is there, on a model with Bluetooth whose adapter is there now or was
  checked at the last self-test.
- `clock`: the clock is set from the network (on firmware, as in ADR 0157).
- `settings`: settings, presets and the other stores were read without error.
- `group`: a follower still follows the leader it followed when soundtapd started. A leader is
  not checked: its followers are theirs to report.

A check that does not apply is left out rather than shown as `ok`. Each read that can wait has
its own five-second bound. Nothing is kept when the self-test is stopped halfway (a reboot, the
power key), or when the speaker is on its own setup network (a first install from USB, Wi-Fi not
set up yet): the next boot runs it then. A daemon whose binary or system user is missing counts
as down, so an update that lost one shows. A factory reset removes the result. The result is
kept in `selftest.json` with the version, served by `GET /api/selftest` and written into the
support bundle. `POST /api/selftest/seen` marks it seen.

Amended 2026-12-26 (owner): the app shows no notice of the self-test, passed or failed. Owners do
not need to be told that an update happened, and the speaker page's card with its OK button
("Update to X: all OK") read as odd and fell outside the design. What a failed check points at
shows under *What's wrong?* (ADR 0157) when that check fails there too, as an ordinary line. The
result is kept with `seen` set from the start, so an older app, which showed an unseen one as that
card, shows nothing either; `POST /api/selftest/seen` stays only for those apps.

To know whether a daemon runs now rather than whether it crash-loops, `supervise` records each
daemon as up when it starts and down when it exits (`counters.DaemonUp`).

The rollback rules and boot marking stay as they are. The self-test runs after the confirmation
and never feeds it: a change there touches the init and update path and needs its own review.

The self-test joins the checks of what is wrong (ADR 0157). Its lines are that ADR's `check` (id,
status; no action yet), and its facts start from `checkFacts`: the amplifier, the clock,
soundtapd's restarts and the daemons at rest come from there, and the self-test adds only what an
update needs looked at (the audio flow, the network link, Spotify's API, which daemons run,
Bluetooth, the stores, the group). The ids the two share (`restarts`, `amp`, `clock`, `spotify`,
`airplay`, `multiroom`) name the same parts in both. Until the amendment above the app said them in
ADR 0157's words and gave the self-test's own ids (`audio`, `network`, `bluetooth`, `settings`,
`group`) lines of their own. `network` is not ADR 0157's `wifi`, which is a weak signal, not a
missing link.

Lost: a self-test that plays a tone (the owner hears nothing unasked); one that rolls back on a
failure (a part missing is not a speaker that does not start, and a rollback loses the fixes);
one that runs at every boot (the owner asked about updates, and a notice at each power cut is
noise).

## Consequences

- An update that broke a part is kept in the support bundle for a bug report. The owner sees it
  under *What's wrong?* only where ADR 0157 has a check for it (`restarts`, `amp`, `clock`,
  `spotify`, `airplay`, `multiroom`), and only once that check's own condition holds: two soundtapd
  restarts, not one, and a daemon only while it rests after a crash loop, not when it is just down.
  A store that did not read counts towards ADR 0157's `fault`, except a settings file from a newer
  build. The other ids (`audio`, `network`, `bluetooth`, `group`) show nowhere in the app.
- Three minutes is a guess at the time Wi-Fi, the clock and the daemons need; a slow network may
  keep a `network` or `clock` failure in the bundle that cleared soon after.
- A follower whose leader leaves the group in those three minutes shows `group` failing.
- A speaker that rolled back is not reported here: its running version is the old one, which
  already has a result.

Later options, each a change of its own: report a rollback (the `firmware-pending.json` target
against the slot that booted); another delay than three minutes; the self-test's own ids as checks
of ADR 0157; telling a follower whose leader left on purpose from one that lost it.

- Do not let the self-test change state or feed the boot confirmation without a separate review.

## Code

- `app/internal/web/selftest.go`: `decideSelfTest`, `selfTestFacts`, `RunSelfTest`,
  `getSelfTest`, `selfTestSeen`, `writeDebugSelfTest`.
- `app/cmd/soundtapd/selftest.go`: `selfTestAfterUpdate`, started from `serveUntilDone`.
- `app/internal/web/checks.go`: `checkFacts`, `check`, which the self-test reuses.
- `app/internal/counters/counters.go`: `DaemonUp`, `DaemonDown`, `DaemonGone`, `DaemonsUp`;
  `app/internal/supervise/supervise.go` sets them.
