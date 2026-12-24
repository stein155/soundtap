// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/web"
	"github.com/stein155/soundtap/app/internal/web/firmware"
)

var errTrialNAND = errors.New("fw_setenv: did not read back")

// fakeTrial is an owner's trial whose answers a test sets; done lists what it was asked to do.
type fakeTrial struct {
	active                          bool
	left                            time.Duration
	approve, canGoBack, back, sound error
	done                            []string
}

func (f *fakeTrial) State() (bool, time.Duration) { return f.active, f.left }

func (f *fakeTrial) Approve(context.Context) error {
	f.done = append(f.done, "approve")

	return f.approve
}

func (f *fakeTrial) CanGoBack() error { return f.canGoBack }

func (f *fakeTrial) GoBack() error {
	f.done = append(f.done, "back")

	return f.back
}

func (f *fakeTrial) Sound(context.Context) error {
	f.done = append(f.done, "sound")

	return f.sound
}

// trialHandler is a server with trial attached (nil: none), whose presses answer press.
func trialHandler(t *testing.T, trial *fakeTrial, press func() error) http.Handler {
	t.Helper()

	srv, _, _ := newServerSrv(t)
	srv.UncachedHealthForTest()
	srv.ReconfigureForTest(func(o *web.Options) {
		o.Panel.Confirm = func(context.Context, string, string) error { return press() }
	})

	if trial != nil {
		srv.AttachTrial(trial)
	}

	return srv.Handler()
}

// On every tested model there is no trial: the state says so and each action is a 409.
func TestTrialRoutesWithoutATrial(t *testing.T) {
	t.Parallel()

	handler := trialHandler(t, nil, func() error {
		t.Error("asked for a press without a trial")

		return nil
	})

	rec := do(t, handler, "GET", "/api/trial", "")

	got := strings.TrimSpace(rec.Body.String())
	if rec.Code != http.StatusOK || got != `{"active":false,"secondsLeft":0}` {
		t.Errorf("GET /api/trial = %d %s", rec.Code, got)
	}

	for path, body := range map[string]string{
		"/api/trial": `{"works":true}`, "/api/trial/back": `{"confirm":true}`, "/api/trial/sound": "",
	} {
		rec := do(t, handler, "POST", path, body)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"conflict"`) {
			t.Errorf("POST %s = %d %s, want 409 conflict", path, rec.Code, rec.Body)
		}
	}
}

func TestTrialState(t *testing.T) {
	t.Parallel()

	trial := &fakeTrial{active: true, left: 90*time.Second + 700*time.Millisecond}
	handler := trialHandler(t, trial, func() error { return nil })

	for _, step := range []struct {
		active bool
		left   time.Duration
		want   string
	}{
		{true, 90*time.Second + 700*time.Millisecond, `{"active":true,"secondsLeft":90}`},
		{true, -time.Minute, `{"active":true,"secondsLeft":0}`},
		{false, time.Hour, `{"active":false,"secondsLeft":0}`},
	} {
		trial.active, trial.left = step.active, step.left
		if got := strings.TrimSpace(do(t, handler, "GET", "/api/trial", "").Body.String()); got != step.want {
			t.Errorf("GET /api/trial = %s, want %s", got, step.want)
		}

		health := do(t, handler, "GET", "/api/health", "").Body.String()
		if warns := strings.Contains(health, "SoundTap is on trial"); warns != step.active {
			t.Errorf("active %v: /api/health warns of the trial: %v", step.active, warns)
		}
	}

	// A bootloader that does not count starts: no promise that the speaker goes back.
	trial.active, trial.left, trial.canGoBack = true, time.Hour, web.ErrNoWayBack

	const stays = `{"active":true,"secondsLeft":3600,"noWayBack":true}`
	if got := strings.TrimSpace(do(t, handler, "GET", "/api/trial", "").Body.String()); got != stays {
		t.Errorf("GET /api/trial = %s, want %s", got, stays)
	}

	health := do(t, handler, "GET", "/api/health", "").Body.String()
	if !strings.Contains(health, "SoundTap is on trial") || strings.Contains(health, "had before in") {
		t.Errorf("/api/health promises a way back that is not there: %s", health)
	}
}

// Every answer of the three actions: the status and code a client acts on, whether the hold
// on the speaker was asked for, and what the trial was asked to do.
func TestTrialActions(t *testing.T) {
	t.Parallel()

	const approve, back, sound = "/api/trial", "/api/trial/back", "/api/trial/sound"

	for _, test := range []struct {
		name, path, body string
		trial            fakeTrial
		press            error
		status           int
		answer           string
		presses          int
		done             []string
	}{
		{
			"approved", approve, `{"works":true}`,
			fakeTrial{},
			nil, 200, `"status":"confirmed"`, 0,
			[]string{"approve"},
		},
		{"works false", approve, `{"works":false}`, fakeTrial{}, nil, 400, "invalid_request", 0, nil},
		{"works missing", approve, `{}`, fakeTrial{}, nil, 400, "invalid_request", 0, nil},
		{"no body", approve, ``, fakeTrial{}, nil, 400, "invalid_request", 0, nil},
		{
			"answered already", approve, `{"works":true}`,
			fakeTrial{approve: web.ErrNoTrial},
			nil, 409, "conflict", 0,
			[]string{"approve"},
		},
		{
			"storage full", approve, `{"works":true}`,
			fakeTrial{approve: syscall.ENOSPC},
			nil, 507, "storage_full", 0,
			[]string{"approve"},
		},
		{
			"approved, not confirmed", approve, `{"works":true}`,
			fakeTrial{approve: web.ErrApprovedUnconfirmed},
			nil, 200, `"status":"kept"`, 0,
			[]string{"approve"},
		},
		{
			"approval not written", approve, `{"works":true}`,
			fakeTrial{approve: syscall.EROFS},
			nil, 500, "internal", 0,
			[]string{"approve"},
		},

		{
			"back", back, `{"confirm":true}`,
			fakeTrial{},
			nil, 200, `"status":"going_back"`, 1,
			[]string{"back"},
		},
		{"back unconfirmed", back, `{"confirm":false}`, fakeTrial{}, nil, 400, "invalid_request", 0, nil},
		{
			"back, a key it does not know", back, `{"confirm":true,"works":false}`,
			fakeTrial{},
			nil, 400, "invalid_request", 0, nil,
		},
		{
			"back, no trial", back, `{"confirm":true}`,
			fakeTrial{canGoBack: web.ErrNoTrial},
			nil, 409, "conflict", 0, nil,
		},
		{
			"back, no counting U-Boot", back, `{"confirm":true}`,
			fakeTrial{canGoBack: web.ErrNoWayBack},
			nil, 501, "unsupported", 0, nil,
		},
		{
			"back, nobody held a key", back, `{"confirm":true}`,
			fakeTrial{},
			web.ErrNotConfirmed, 403, "not_confirmed", 1, nil,
		},
		{
			"back, answered during the hold", back, `{"confirm":true}`,
			fakeTrial{back: web.ErrNoTrial},
			nil, 409, "conflict", 1,
			[]string{"back"},
		},
		{
			"back during an install", back, `{"confirm":true}`,
			fakeTrial{back: firmware.ErrInstallBusy},
			nil, 409, "busy", 1,
			[]string{"back"},
		},
		{
			"back, write failed", back, `{"confirm":true}`,
			fakeTrial{back: errTrialNAND},
			nil, 500, "internal", 1,
			[]string{"back"},
		},

		{"sound", sound, ``, fakeTrial{}, nil, 200, `"status":"playing"`, 0, []string{"sound"}},
		{
			"sound while muted", sound, ``,
			fakeTrial{sound: web.ErrTrialMuted},
			nil, 412, "precondition_failed", 0,
			[]string{"sound"},
		},
		{
			"sound that never came out", sound, ``,
			fakeTrial{sound: web.ErrTrialSilent},
			nil, 503, "unavailable", 0,
			[]string{"sound"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			trial, presses := test.trial, 0
			trial.active, trial.left = true, time.Hour
			handler := trialHandler(t, &trial, func() error {
				presses++

				return test.press
			})

			rec := do(t, handler, "POST", test.path, test.body)
			if rec.Code != test.status || !strings.Contains(rec.Body.String(), test.answer) {
				t.Errorf("POST %s %s = %d %s, want %d with %s",
					test.path, test.body, rec.Code, rec.Body, test.status, test.answer)
			}

			if presses != test.presses || !slices.Equal(trial.done, test.done) {
				t.Errorf("%d presses and %v done, want %d and %v", presses, trial.done, test.presses, test.done)
			}
		})
	}
}

// The approval is about one speaker: a backup of a speaker that has it does not carry it, and
// restoring that backup neither takes it from a speaker nor gives it to another.
func TestTheTrialsApprovalStaysOutOfBackups(t *testing.T) {
	t.Parallel()

	const name = "trial-approved"

	approved, fresh := t.TempDir(), t.TempDir()

	err := os.WriteFile(filepath.Join(approved, name), []byte("approved\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	srv, _, _ := newServerAt(t, approved)
	other, _, _ := newServerAt(t, fresh)

	saved := do(t, srv.Handler(), "GET", "/api/backup", "").Body.String()
	if strings.Contains(saved, "trial") {
		t.Errorf("the backup mentions the trial: %s", saved)
	}

	for home, server := range map[string]*web.Server{approved: srv, fresh: other} {
		if rec := do(t, server.Handler(), "POST", "/api/restore", saved); rec.Code != http.StatusOK {
			t.Fatalf("restore = %d %s", rec.Code, rec.Body)
		}

		_, err := os.Stat(filepath.Join(home, name))
		if there := err == nil; there != (home == approved) {
			t.Errorf("after a restore the approval is there: %v, want %v", there, home == approved)
		}
	}
}
