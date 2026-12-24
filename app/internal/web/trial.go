// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/web/apierror"
	"github.com/stein155/soundtap/app/internal/web/firmware"
)

// trialBackPath sends an untested model back to the software it had before.
const trialBackPath = "/api/trial/back"

// What an OwnerTrial refuses with.
var (
	// ErrNoTrial is a boot that does not wait for its owner: another model, a confirmed
	// boot, or a trial that was answered already.
	ErrNoTrial = errors.New("this start is not on trial, or its trial was answered already")
	// ErrNoWayBack is a U-Boot that does not count starts: a restart would lead back here.
	ErrNoWayBack = errors.New("this speaker's bootloader does not count starts, so it cannot go back by itself")
	// ErrApprovedUnconfirmed is an approval that is kept while the confirmation in U-Boot's
	// environment failed; the next start confirms.
	ErrApprovedUnconfirmed = errors.New("the approval is kept, but confirming this start failed; " +
		"the speaker tries again at its next start")
	// ErrTrialMuted is a test sound nobody would hear.
	ErrTrialMuted = errors.New("the speaker is muted or its volume is 0")
	// ErrTrialSilent is a test sound that never reached the speaker's audio output.
	ErrTrialSilent = errors.New("the test sound did not reach the speaker's audio output")
)

// OwnerTrial is the trial of a model nobody has tested (ADR 0146): this boot waits for its
// owner to say that sound and network work.
type OwnerTrial interface {
	// State says whether this boot waits for the answer, and how long until the speaker goes
	// back by itself.
	State() (active bool, left time.Duration)
	// Approve keeps the approval for good and lets the boot confirm. It returns nil once the
	// boot is confirmed or its confirmation is on its way.
	Approve(ctx context.Context) error
	// CanGoBack is what GoBack would refuse with now, asked before the hold on the speaker.
	CanGoBack() error
	// GoBack restarts the speaker into the software it had before, a moment later.
	GoBack() error
	// Sound plays the test sound, and returns once it reaches the audio output.
	Sound(ctx context.Context) error
}

// AttachTrial hands the owner's trial over on an untested model; without it the routes
// answer that there is none. Call before serving starts.
func (s *Server) AttachTrial(trial OwnerTrial) {
	s.trial = trial
	if s.fw != nil {
		s.fw.SetOwnerAsked(func() bool {
			active, _ := trial.State()

			return active
		})
	}
}

// GoBack counts this trial boot out and restarts the speaker into the slot that booted
// before it; failed runs when the restart did not work (firmware.Handler.GoBack).
func (s *Server) GoBack(failed func()) error {
	err := s.fw.GoBack(failed)
	if err != nil {
		return fmt.Errorf("go back: %w", err)
	}

	return nil
}

// trialState is GET /api/trial's answer.
type trialState struct {
	Active      bool  `json:"active"`
	SecondsLeft int64 `json:"secondsLeft"`
	// NoWayBack: U-Boot does not count this speaker's starts, so nothing goes back by itself.
	NoWayBack bool `json:"noWayBack,omitempty"`
}

// trialNow is the trial as it stands.
func (s *Server) trialNow() trialState {
	if s.trial == nil {
		return trialState{Active: false, SecondsLeft: 0, NoWayBack: false}
	}

	active, left := s.trial.State()
	if !active {
		return trialState{Active: false, SecondsLeft: 0, NoWayBack: false}
	}

	return trialState{
		Active: true, SecondsLeft: max(int64(left/time.Second), 0),
		NoWayBack: errors.Is(s.trial.CanGoBack(), ErrNoWayBack),
	}
}

func (s *Server) getTrial(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.trialNow())
}

// approveTrial keeps SoundTap on this speaker. No press: nobody has tested the keys of these
// models, and on every other model the same confirmation comes by itself after a minute.
func (s *Server) approveTrial(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Works bool `json:"works"`
	}

	err := decodeJSONStrict(w, r, tinyBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	if !body.Works {
		s.badRequest(w, "works must be true; POST "+trialBackPath+" goes back", nil)

		return
	}

	err = ErrNoTrial
	if s.trial != nil {
		err = s.trial.Approve(r.Context())
	}

	// Kept, so the question is answered; an approval that could not be written is an error.
	if errors.Is(err, ErrApprovedUnconfirmed) {
		s.log.Warn("trial", "err", err)
		writeJSON(w, http.StatusOK, map[string]string{"status": "kept"})

		return
	}

	if err != nil {
		s.trialFailed(w, "approve SoundTap", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "confirmed"})
}

// leaveTrial goes back to the software the speaker had before. The body and the trial are
// checked before the hold on the speaker is asked for (pressesInHandler): what cannot be
// done is refused at once instead of after a walk to the speaker.
func (s *Server) leaveTrial(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}

	err := decodeJSONStrict(w, r, tinyBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	if !body.Confirm {
		s.badRequest(w, "confirm must be true", nil)

		return
	}

	err = ErrNoTrial
	if s.trial != nil {
		err = s.trial.CanGoBack()
	}

	if err != nil {
		s.trialFailed(w, "go back", err)

		return
	}

	if !s.pressed(w, r) {
		return
	}

	err = s.trial.GoBack() // checks again: the trial may have been answered meanwhile
	if err != nil {
		s.trialFailed(w, "go back", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "going_back"})
}

func (s *Server) playTrialSound(w http.ResponseWriter, r *http.Request) {
	err := ErrNoTrial
	if s.trial != nil {
		err = s.trial.Sound(r.Context())
	}

	if err != nil {
		s.trialFailed(w, "play the test sound", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": statusPlaying})
}

// trialFailed answers what an OwnerTrial refused or could not do; what names the action.
func (s *Server) trialFailed(w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, ErrNoTrial), errors.Is(err, flash.ErrNotOnTrial):
		apiError(w, http.StatusConflict, ErrNoTrial.Error())
	case errors.Is(err, firmware.ErrInstallBusy):
		apiErrorCode(w, http.StatusConflict, apierror.Busy, firmware.ErrInstallBusy.Error())
	case errors.Is(err, ErrNoWayBack):
		apiError(w, http.StatusNotImplemented, ErrNoWayBack.Error())
	case errors.Is(err, ErrTrialMuted):
		apiError(w, http.StatusPreconditionFailed, ErrTrialMuted.Error())
	case errors.Is(err, ErrTrialSilent):
		apiError(w, http.StatusServiceUnavailable, ErrTrialSilent.Error())
	default:
		s.fail(w, what+" failed", err)
	}
}

// trialWarning is /api/health's line while this boot waits for its owner; "" otherwise.
func (s *Server) trialWarning() string {
	trial := s.trialNow()
	if !trial.Active {
		return ""
	}

	if trial.NoWayBack {
		return "SoundTap is on trial on this untested model and waits for its owner's approval (POST /api/trial); " +
			ErrNoWayBack.Error()
	}

	return fmt.Sprintf("SoundTap is on trial on this untested model: without its owner's approval (POST /api/trial) "+
		"it goes back to the software it had before in %s", time.Duration(trial.SecondsLeft)*time.Second)
}
