// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/childproc"
	"github.com/stein155/soundtap/app/internal/display"
	"github.com/stein155/soundtap/app/oled"
	"github.com/stein155/soundtap/app/oled/screen"
)

// A reboot logs the kernel's reboot mode as it stands just before it; a missing or empty
// file logs unknown.
func TestLogRebootMode(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	for _, step := range []struct {
		file *string
		want string
	}{
		{new("cold\n"), "rebootMode=cold"},
		{new("warm\n"), "rebootMode=warm"},
		{new(""), "rebootMode=unknown"},
		{nil, "rebootMode=unknown"},
	} {
		path := filepath.Join(dir, "mode")
		_ = os.Remove(path)

		if step.file != nil {
			err := os.WriteFile(path, []byte(*step.file), 0o600)
			if err != nil {
				t.Fatal(err)
			}
		}

		var out bytes.Buffer

		logRebootMode(slog.New(slog.NewTextHandler(&out, nil)), path)

		if line := out.String(); !strings.Contains(line, `msg=rebooting `+step.want+"\n") {
			t.Errorf("logged %q, want %s", line, step.want)
		}
	}
}

// errFilterRefused stands in for the kernel's refusal of the filter.
var errFilterRefused = errors.New("refused by the kernel")

// denyRoot leaves a filter it finds alone, installs one when soundtapd was started without,
// and runs on when the kernel refuses; the two faults are logged and stand in /api/health.
// Not parallel: it reads the daemon's one list of problems.
//
//nolint:paralleltest // shares the process-wide problems list
func TestDenyRoot(t *testing.T) {
	for _, step := range []struct {
		name     string
		filtered bool
		install  error
		want     rootFilter
		log      string
		problem  string
	}{
		{"born filtered", true, errFilterRefused, filterBorn, "level=INFO msg=\"seccomp filter on", ""},
		{"set late", false, nil, filterLate, "level=WARN msg=\"seccomp filter set late", "seccomp filter set late"},
		{"refused", false, errFilterRefused, filterMissing, "level=ERROR msg=\"no seccomp filter", "no seccomp filter"},
	} {
		problems.clear(problemRootFilter)

		var out bytes.Buffer

		installs := 0
		install := func() error {
			installs++

			return step.install
		}

		got := denyRoot(slog.New(slog.NewTextHandler(&out, nil)), func() bool { return step.filtered }, install)

		if got != step.want || !strings.Contains(out.String(), step.log) {
			t.Errorf("%s: state %d, logged %q; want state %d and %s", step.name, got, out.String(), step.want, step.log)
		}

		if step.filtered && installs != 0 {
			t.Errorf("%s: installed a second filter", step.name)
		}

		list := strings.Join(problems.list(), "\n")
		if (step.problem == "") != (list == "") || !strings.Contains(list, step.problem) {
			t.Errorf("%s: health warnings %q, want %q", step.name, list, step.problem)
		}
	}

	problems.clear(problemRootFilter)
}

// The probe exits 0 only when soundtapd was started with the filter and every call was
// refused: a filter set late refuses the same calls and must not pass for one set before
// the exec.
func TestDenyRootCheck(t *testing.T) {
	t.Parallel()

	answer := func(err error) func() []childproc.RootAttempt {
		return func() []childproc.RootAttempt { return []childproc.RootAttempt{{Call: "setuid(0)", Err: err}} }
	}

	refused, taken := answer(syscall.EPERM), answer(nil)

	for _, step := range []struct {
		state    rootFilter
		attempts func() []childproc.RootAttempt
		want     int
	}{
		{filterBorn, refused, 0},
		{filterLate, refused, exitNotBorn},
		{filterMissing, taken, exitRootTaken},
		{filterBorn, taken, exitRootTaken},
		{filterNotNeeded, refused, exitNotChecked},
	} {
		got := denyRootCheck(step.state, step.attempts)
		if got != step.want {
			t.Errorf("state %d: exit %d, want %d", step.state, got, step.want)
		}
	}
}

// A reboot puts U-Boot's first frame on the panel, over the network card's greetings: the
// panel keeps its last frame while the speaker goes down.
//
//nolint:paralleltest // sets PATH and the process-wide rebootScreen
func TestRebootShowsTheBootFrame(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no reboot command: this one must fail, not happen

	path := filepath.Join(t.TempDir(), "fb0")

	err := os.WriteFile(path, make([]byte, oled.Width*oled.Height), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	disp := display.New(ctx, path, nil, quietLog())

	defer func() { cancel(); <-disp.Done() }()

	showRebootsOn(disp)
	defer rebootScreen.Store(nil)

	shows := func(want []byte) {
		t.Helper()

		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if got, _ := os.ReadFile(path); bytes.Equal(got, want) {
				return
			}

			if time.Now().After(deadline) {
				t.Fatal("the panel never showed the frame")
			}
		}
	}

	greeting := screen.Netcard(27, 5).Pix(15)
	disp.SetOverlay(display.Content{Frame: greeting, Fade: 0})
	shows(greeting)

	if rebootSystemContext(ctx) == nil {
		t.Fatal("a reboot without a reboot command worked")
	}

	shows(screen.Boot(0).Pix(15))
}
