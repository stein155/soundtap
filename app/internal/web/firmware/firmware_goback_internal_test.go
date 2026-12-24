// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/stu"
	"github.com/stein155/soundtap/app/internal/ubootenv/ubootenvtest"
)

var errNoRestart = errors.New("reboot failed")

// backServer is a trialServer whose restart runs at once and answers with restart.
func backServer(t *testing.T, nand *fakeFlash, restart func() error) *Handler {
	t.Helper()

	handler := trialServer(t, nand)
	handler.restartDelay = time.Nanosecond
	handler.SetReboot(restart)

	return handler
}

func wantCount(t *testing.T, nand *fakeFlash, want string) {
	t.Helper()

	env := envOf(t, nand)
	if count, _ := env.Get("bootcount"); count != want {
		t.Errorf("bootcount = %q, want %q", count, want)
	}

	if pending, _ := env.Get("upgrade_available"); pending != "1" {
		t.Errorf("upgrade_available = %q, want the trial left standing", pending)
	}
}

// Going back writes the count at the limit once, and restarts with the operations lock held:
// no install starts in between.
func TestGoBackCountsTheTrialOutAndRestarts(t *testing.T) {
	t.Parallel()

	nand := newFakeFlash()
	restarted := make(chan bool, 1)

	var handler *Handler

	handler = backServer(t, nand, func() error {
		free := handler.firmware.mu.TryLock()
		restarted <- !free

		return nil
	})

	err := handler.GoBack(func() { t.Error("the restart was called failed") })
	if err != nil {
		t.Fatal(err)
	}

	if held := <-restarted; !held {
		t.Error("the operations lock was free at the restart")
	}

	wantCount(t, nand, "4")

	if writes := nandWrites(nand); len(writes) != 1 {
		t.Errorf("wrote %v, want one environment write", writes)
	}
}

// A failed environment write, a slot that is not on trial and a running operation each leave
// the speaker running, with the lock free again (or still the other operation's).
func TestGoBackRestartsNothingOnAnError(t *testing.T) {
	t.Parallel()

	noRestart := func() error {
		t.Error("restarted")

		return nil
	}

	nand := newFakeFlash()
	handler := backServer(t, nand, noRestart)
	handler.flashRunner = func(io.Reader, string, ...string) error { return errInjected }

	err := handler.GoBack(func() {})
	if !errors.Is(err, errInjected) {
		t.Errorf("a failed write: %v", err)
	}

	if !handler.firmware.mu.TryLock() {
		t.Fatal("the lock stayed taken after a failed write")
	}

	err = handler.GoBack(func() {})
	if !errors.Is(err, ErrInstallBusy) {
		t.Errorf("during another operation: %v", err)
	}

	handler.firmware.mu.Unlock()

	nand = newFakeFlash()
	handler = backServer(t, nand, noRestart)
	env := envOf(t, nand)
	env.Delete("upgrade_available")

	err = ubootenvtest.Image(nand.writes, "/dev/mtd5", "/dev/mtd4", env)
	if err != nil {
		t.Fatal(err)
	}

	err = handler.GoBack(func() {})
	if !errors.Is(err, flash.ErrNotOnTrial) || len(nandWrites(nand)) != 0 {
		t.Errorf("a confirmed slot: %v, wrote %v", err, nandWrites(nand))
	}
}

// POST /api/reboot clears a trial's count, as a deliberate restart is no failed one. Once the
// trial was counted out it must not: that count is the way back.
func TestRebootKeepsTheWayBack(t *testing.T) {
	t.Parallel()

	nand := newFakeFlash()
	failed := make(chan struct{})
	restarts := make(chan struct{}, 2)
	handler := backServer(t, nand, func() error {
		restarts <- struct{}{}

		return errNoRestart
	})
	handler.SetBootGuard(func(_ uint32, settle func(bool) error) error { return settle(false) })

	err := handler.GoBack(func() { close(failed) })
	if err != nil {
		t.Fatal(err)
	}

	<-restarts
	<-failed

	rec := httptest.NewRecorder()
	handler.reboot(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/reboot",
		strings.NewReader(`{"confirm":true}`)))

	if rec.Code != http.StatusOK {
		t.Fatalf("reboot = %d %s", rec.Code, rec.Body)
	}

	wantCount(t, nand, "4")
	<-restarts
}

// While the owner has not answered, a refused install names that, not a minute's wait.
func TestInstallRefusalNamesTheOwnersTrial(t *testing.T) {
	t.Parallel()

	nand := newFakeFlash()
	handler := trialServer(t, nand)
	handler.SetOwnerAsked(func() bool { return true })
	strictSigning(t, handler)

	rec := postUnsigned(t, handler, universalPackage(t, stu.ExpectedSoundTapTri), installPath, confirmInstall)
	refusedOnTrial(t, "an upload", rec, nand)

	if !strings.Contains(rec.Body.String(), "until its owner says") {
		t.Errorf("refusal %s does not name the owner's trial", rec.Body)
	}
}
