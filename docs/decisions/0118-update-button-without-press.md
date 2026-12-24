# 0118. A speaker updates itself from the project's releases, without a press

Status: accepted — 2026-11-25, revised 2026-12-21

## Context

SoundTap ships as one signed release, an STU ([ADR 0140](0140-one-soundtap-release.md)).
Without a route of its own a speaker gets a release only when its owner hears about it,
downloads the asset and its `.sig` and uploads both; a production image has no SSH
([ADR 0119](0119-no-ssh-in-production.md)), so a fix reached nobody by itself.

Dangerous routes wait for a key held on the speaker ([ADR 0055](0055-household-token-and-windows.md)).
Applied to the routine Update button, that made every update a trip to the speaker. The latest
release is a narrow target: the update manager fetches only tags the project publishes, and
only a package signed with a release key installs ([ADR 0048](0048-signed-updates.md)), so
someone who presses the button can only move the speaker to that release.

## Decision

`GET /api/releases` reports `core`: the running version (`/etc/soundtap/os-version`) and the
highest release of this repository (`update.Repo`) the speaker is offered when it is newer. A
release counts when it is neither a draft nor withdrawn (a release whose notes have a line
starting with `Withdrawn:`, [RELEASING.md](../../RELEASING.md#withdrawing-a-release)); a
prerelease is offered only when the running version is an alpha itself
([ADR 0140](0140-one-soundtap-release.md#alphas-prereleases-before-the-hardware-approval)). The
release list is cached for ten minutes. A development image whose version is not a release or
alpha version is offered nothing.

`POST /api/core-update` installs that release and only that one, without a press: the
speaker fetches it itself and it is signed ([ADR 0048](0048-signed-updates.md)). Home
Assistant's update entity, MQTT and the panel's update chord start the same install. It writes
the spare slot and the boot chain. The speaker fetches the release's `.sig`, refuses it unless
it says kind `core`, profile production and the tag's version, then streams the `.stu` from
GitHub straight into the install of `POST /api/firmware?install=1` with the plain `install`
confirmation. There is
one install path, whichever way the package arrived. Nothing is stored whole, and a browser
that closes halfway does not stop it. The answer is the install's report. Once the new slot is
written and selected and the report saved, the speaker restarts into it on its own, a moment
after the answer (`restarting: true`); it never restarts after a failure, nor when the report
could not be saved. The boot confirmation and rollback of
[ADR 0010](0010-ab-slots-boot-confirm-rollback.md) keep the way back, and for that reason it
answers 409 `boot_unconfirmed` before it writes anything while the running slot is still on
trial: the spare slot is then the only one that has proven it boots. `POST /api/reboot`
itself keeps its press for a manual restart.

On the Updates page, *Update* on a newer release asks once in a short sheet (it takes a few
minutes and the speaker restarts; Start or Cancel), as the Bose app asks, and then starts with
no press. The page over the app then follows the speaker away and back. The owner can close
that page and use the rest of the app meanwhile, other speakers included: the update goes on,
the speaker's controls wait for it, and a notice above the player (or the speaker's Updates
page) opens the page again.

The upload `POST /api/firmware?install=1` waits for the press for every package, signed or
not: the `.sig` of a public release can be sent with another body, and the STU route writes
the body into the fallback slot before it compares the digest
([ADR 0048](0048-signed-updates.md), [ADR 0055](0055-household-token-and-windows.md)). Every
other route of ADR 0055 keeps its press.

Nothing here asks GitHub before the clock is set ([ADR 0125](0125-time-sources-and-clock-gating.md)).

Alternatives that lost: upload only (a production speaker should update itself without a
computer); a second install path inside `internal/update` (the checks and the rollback would
exist twice); the press on the update (until 2026-11-25: the owner decided a fetched signed
release is enough); a separate reboot button after the install, behind its own press (a
release should update after one question in the app); no press on a signed upload (until
2026-11-25: a replayed `.sig` let anyone on the LAN wipe the fallback slot).

## Consequences

- The Updates page shows *Update* for a newer release next to the uploads; Home Assistant's
  update entity installs the same release.
- A production speaker updates from the web UI, an app or a script with nobody at the speaker.
  The request stays open for the minutes the download and the NAND write take; the speaker
  then restarts by itself, so playback stops without a further question. Someone on the LAN
  can start that at a bad moment; the speaker restarts on the new release and nothing else
  changes.
- No route without a press installs an older release: `POST /api/core-update` takes only the
  newest one. An older release goes in only as an upload, behind the press.
- A release the owner has not published (a draft, signed or not) or has withdrawn is never
  offered.
- Speakers see releases anonymously only while the repository is public; otherwise the release
  list is unreachable and the UI says so.

## Code

- `app/internal/update/update.go`: `update.Repo`, `Manager.Releases`, `Release.Withdrawn`,
  `Manager.LatestCore`, `Manager.OpenCore`, `Manager.UpdateToLatest`.
- `app/internal/web/web.go`: `updateCore` (`POST /api/core-update`).
- `app/internal/web/about.go:releases`: `GET /api/releases`.
- `app/internal/web/firmware/firmware.go:InstallStream`: the shared install steps, and
  `restartAfterInstall`, the restart after the install.
- `app/cmd/soundtapd/wiring.go:updateChord`: the panel's update chord.
- `app/frontend/src/hooks/useCoreUpdate.ts`: the update the Updates page follows, started after
  its one question (`components/organisms/settings/UpdateSettings/UpdateConfirm.tsx`);
  `hooks/updates.ts` holds it for the whole page, and `UpdateSettings/UpdateScreen.tsx` is the
  page over the app and the notice that brings it back.
