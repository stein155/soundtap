// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/sleeptimer"
)

// The sleep timer and the power switch: the two ways a person turns the speaker off
// from the interface, and the one place that decides what "off" does.
//
// The timer runs here, on the speaker, and not in the page. A sleep timer is set by
// somebody about to stop looking at their phone; a countdown in a browser tab dies with
// the tab, the screen lock or the phone's battery saver, and the radio plays on all
// night. It is deliberately in memory only: a speaker that reboots comes up in standby,
// so a timer that survived the reboot would have nothing left to turn off. The one reboot
// that plays on is the SoundTouch 300's bar reboot, which takes the timer along
// (SleepLeft, ResumeSleep).

// sleepMaxMinutes is the longest timer the API accepts. Four hours covers falling asleep
// to a long programme; anything longer is a typo, not a sleep timer.
const sleepMaxMinutes = 240

// sleepMaxBody bounds the small JSON bodies of POST /api/sleep and POST /api/power.
const sleepMaxBody = 1024

func (s *Server) getSleep(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.sleep.View())
}

// postSleep sets ({"minutes": 1..240}) or cancels ({"minutes": 0}) the sleep timer. A
// new value replaces the old one rather than adding to it, which is what the buttons in
// the UI mean. Setting one in standby is refused (409): there is nothing to turn off.
func (s *Server) postSleep(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Minutes *int `json:"minutes"`
	}

	err := decodeJSON(w, r, sleepMaxBody, &body)
	if err != nil || body.Minutes == nil {
		s.badRequest(w, "minutes required", err)

		return
	}

	if *body.Minutes < 0 || *body.Minutes > sleepMaxMinutes {
		s.badRequest(w, fmt.Sprintf("minutes must be 0..%d", sleepMaxMinutes), nil)

		return
	}
	// A timer set in standby would cut off whatever is played next at the old endsAt.
	if *body.Minutes > 0 && s.inStandby(r.Context()) {
		apiError(w, http.StatusConflict, "the speaker is in standby")

		return
	}

	// A timer cancelled or replaced while it faded out gives the volume back. Its fade is
	// taken before the new timer starts, whose own fade must not be undone.
	old := s.takeSleepFade()

	//nolint:contextcheck // the timer runs on its own, long after this request
	s.sleep.Set(*body.Minutes, s.sleepMinute(), s.sleepFadeFor(), s.sleepRetryEvery(), s.sleepExpired)
	//nolint:contextcheck // the levels go back past this request
	safego.Go("sleep.restore", func() { s.giveSleepFade(old) })

	if *body.Minutes > 0 {
		s.log.Info("sleep timer set", "minutes", *body.Minutes)
	}

	s.hub.nudge()
	writeJSON(w, http.StatusOK, s.sleep.View())
}

// sleepRetryEvery is how long an expired timer waits before it tries standby again.
func (s *Server) sleepRetryEvery() time.Duration {
	if s.sleepRetry > 0 {
		return s.sleepRetry
	}

	return sleeptimer.RetryEvery
}

// SleepLeft is the sleep timer that runs, for the intent of the SoundTouch 300's bar reboot:
// the minutes it was set for and what is left of it; 0 minutes when none runs.
func (s *Server) SleepLeft() (int, time.Duration) { return s.sleep.Left() }

// ResumeSleep sets the timer of minutes again with left to go, once the bar reboot has
// started again what played. A timer the owner set while the bar came back stays.
func (s *Server) ResumeSleep(minutes int, left time.Duration) {
	if set, _ := s.sleep.Left(); set > 0 {
		return
	}

	s.sleep.Resume(minutes, left, s.sleepFadeFor(), s.sleepRetryEvery(), s.sleepExpired)
	s.log.Info("sleep timer goes on after the bar reboot", "minutes", minutes, "left", left.Round(time.Second))
	s.hub.nudge()
}

// sleepExpired is the timer going off: the first attempt fades out over the timer's last
// half minute (sleep_fade.go), then each does exactly what POST /api/stop does. run is the
// timer's own context, cancelled when the timer is cancelled or replaced, so a timer
// stopped while this runs does not reach standby. A failure is returned so the timer
// tries again (sleeptimer.Attempts). Once it has turned the speaker off, or was cancelled
// or replaced, the volume the fade took is given back. A failed standby keeps the music
// faded, also after the last attempt: the next standby or timer gives it back.
func (s *Server) sleepExpired(run context.Context, attempt int) (err error) {
	defer func() {
		if err == nil || run.Err() != nil {
			s.restoreSleepFade() //nolint:contextcheck // run may be over: the levels go back regardless
		}
	}()

	if attempt == 1 {
		s.fadeOut(run, s.sleepFadeFor())
	}

	ctx, cancel := context.WithTimeout(run, 6*time.Second+s.offSlack)
	defer cancel()

	err = s.enterStandby(ctx)
	if err != nil {
		if run.Err() != nil {
			return err // cancelled or replaced: nothing failed
		}

		if attempt >= sleeptimer.Attempts {
			s.log.Warn("sleep timer: standby failed; giving up", "attempt", attempt, "err", err)
		} else {
			s.log.Warn("sleep timer: standby failed; will retry", "attempt", attempt, "err", err)
		}

		s.hub.nudge()

		return err
	}

	s.log.Info("sleep timer: standby")

	return nil
}

// enterStandby is "off" from a person: POST /api/stop, POST /api/power {"on":false} and
// the sleep timer all come here, so they cannot drift apart. It records what was playing
// in the recent list first (standby wipes it), then puts the speaker in standby. What
// standby itself implies -- the sleep timer has nothing left to do, followers are let go
// -- is standbyEntered, which runs for every standby, not just these.
func (s *Server) enterStandby(ctx context.Context) error {
	s.snapshotRecent(ctx)
	// The snapshot is I/O; a sleep timer cancelled meanwhile must not still turn off.
	err := ctx.Err()
	if err != nil {
		return fmt.Errorf("before standby: %w", err)
	}

	err = s.backend.EnterStandby(ctx)
	if err != nil {
		return fmt.Errorf("enter standby: %w", err)
	}

	if !s.standbyWatched.Load() {
		// A backend that does not report standby itself: do it here, for the paths
		// that come through this function at least.
		s.standbyHappened(ctx)
	}

	s.hub.nudge()

	return nil
}

// standbyNotifier is a backend that reports every transition into standby -- the
// POWER key, auto-off, POST /api/source STANDBY, MQTT, a source session ending -- not
// only the ones the web API asked for. The in-process speaker state is one.
type standbyNotifier interface {
	OnStandby(fn func())
}

// WatchStandby has b report every standby to this server, so the sleep timer is
// cancelled and followers are released however the speaker was turned off. soundtapd
// wires its speaker state here.
func (s *Server) WatchStandby(b standbyNotifier) {
	b.OnStandby(s.standbyEntered)
	s.standbyWatched.Store(true)
}

// standbyEntered is what standby means beyond the amp going quiet, whatever caused it:
// a running sleep timer has nothing left to turn off (and gives back the volume its fade
// took), a sounding alarm is dismissed, and the followers are released
// when this speaker's owner asked for groups not to outlive it (a stereo pair always
// outlives it: standby is the pair's, see WatchLeaderPower; plain speakers that follow the
// pair go). Followers keep playing
// a stream that has gone silent otherwise. Both steps are cheap and non-blocking, so
// this is safe to run on the backend's goroutine.
//
// The sleep timer is cancelled only once standby has happened: if the speaker could not
// be turned off, a timer that tries again is still what the person wanted. A timer set
// while an older one was turning the speaker off is not the one that ran out, and stays.
func (s *Server) standbyEntered() {
	s.standbyHappened(context.Background())
}

// standbyHappened is standbyEntered for a caller that holds a context.
func (s *Server) standbyHappened(ctx context.Context) {
	s.sleep.CancelFiring()
	s.restoreSleepFadeLater()
	s.dismissAlarm(ctx)

	if s.settings != nil && !s.settings.Get().Multiroom.KeepGroups() {
		env := s.groupEnv()
		if s.Paired() {
			// The partner's standby is the pair's; a plain speaker that follows the pair goes.
			env.FollowerPeers = s.followersOfSide(false)
		}
		//nolint:contextcheck // the followers are released in the background, past standby
		s.group.ReleaseFollowers(env)
	}

	s.hub.nudge()
}

// inStandby reports whether the speaker is known to be in standby.
func (s *Server) inStandby(ctx context.Context) bool {
	np, err := s.backend.NowPlaying(ctx)

	return err == nil && np.Source == standbySource
}

// power is the on/off switch.
//
// Off is standby, exactly as POST /api/stop. On is Backend.Wake, and on this speaker that
// means less than "start playing what played before": speakerstate leaves standby into
// the last source it can replay by itself -- a tuned TuneIn station, which starts
// buffering and plays again, or AUX. A source that needs a phone to push to it (Spotify,
// AirPlay, Bluetooth, UPnP) has no session left after standby, so waking into it would
// show a source producing nothing; the speaker wakes into TuneIn instead, which without a
// station is on but silent (STOP_STATE). Waking a speaker that is already on does nothing.
func (s *Server) power(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On *bool `json:"on"`
	}

	err := decodeJSON(w, r, sleepMaxBody, &body)
	if err != nil || body.On == nil {
		s.badRequest(w, "on required", err)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second+s.offSlack)
	defer cancel()

	if !*body.On {
		err := s.enterStandby(ctx)
		if err != nil {
			s.fail(w, "power off failed", err)

			return
		}

		writeJSON(w, http.StatusOK, map[string]bool{"on": false})

		return
	}
	// On is the power key, not a bare wake: it resumes what played last.
	if s.inStandby(ctx) {
		err := s.backend.Key(ctx, "POWER")
		if err != nil {
			s.fail(w, "power on failed", err)

			return
		}
	}

	s.hub.nudge()
	writeJSON(w, http.StatusOK, map[string]bool{"on": true})
}
