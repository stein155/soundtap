// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/bco"
)

// The flashes' failures in these tests.
var (
	errNoBCO  = errors.New("no BCO")
	errCutOff = errors.New("cut off")
)

// autoInstall is bco.AutoInstall with the tests' context and log.
func autoInstall(
	image, marker string, ownApp func() bool, flash func(context.Context, []byte) (string, error),
) (bool, error) {
	flashed, err := bco.AutoInstall(context.Background(), image, marker, ownApp, flash, nil, io.Discard)
	if err != nil {
		return flashed, fmt.Errorf("AutoInstall: %w", err)
	}

	return flashed, nil
}

func TestAutoInstallOncePerImage(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	image, marker := filepath.Join(dir, "app.bcd"), filepath.Join(dir, "nv", "bco-image")

	err := os.WriteFile(image, []byte("own image"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	calls, runsOwn := 0, true
	own := func() bool { return runsOwn }

	fail := func(_ context.Context, img []byte) (string, error) {
		calls++

		_, cerr := bco.CheckAppImage(img)
		if cerr != nil {
			t.Fatalf("flash got an image CheckAppImage refuses: %v", cerr)
		}

		return "", errNoBCO
	}

	_, err = autoInstall(image, marker, own, fail)
	if err == nil {
		t.Fatal("flash error not reported")
	}
	// Failed once: the next boot leaves the BCO alone.
	_, err = autoInstall(image, marker, own, fail)
	if err != nil || calls != 1 {
		t.Fatalf("retried a failed image: calls=%d err=%v", calls, err)
	}
	// A new OS image is tried again.
	err = os.WriteFile(image, []byte("next image"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	succeed := func(context.Context, []byte) (string, error) {
		calls++

		return "link-2", nil
	}

	flashed, err := autoInstall(image, marker, own, succeed)
	if err != nil || calls != 2 || !flashed {
		t.Fatalf("new image: calls=%d flashed=%v err=%v", calls, flashed, err)
	}
	// Installed and running: left alone.
	flashed, err = autoInstall(image, marker, own, succeed)
	if err != nil || calls != 2 || flashed {
		t.Fatalf("reflashed a BCO that runs the image: calls=%d flashed=%v err=%v", calls, flashed, err)
	}
	// Stock flashed back over it: installed again.
	runsOwn = false

	_, err = autoInstall(image, marker, own, succeed)
	if err != nil || calls != 3 {
		t.Fatalf("BCO back on stock: calls=%d err=%v", calls, err)
	}
}

// A flash cut off after the erase leaves the BCO without an app, and the speaker without a
// network: it is tried again on every call, also on later boots, with no limit.
func TestAutoInstallRetriesWhileNoOwnApp(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	image, marker := filepath.Join(dir, "app.bcd"), filepath.Join(dir, "nv", "bco-image")

	err := os.WriteFile(image, []byte("own image"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	none := func() bool { return false }
	calls := 0
	fail := func(context.Context, []byte) (string, error) {
		calls++

		return "", errCutOff
	}

	// One attempt per call, and every failure asks for another while no own app runs.
	for want := 1; want <= 5; want++ {
		_, err = autoInstall(image, marker, none, fail)
		if err == nil || calls != want || !bco.RetryInstall(err, none) {
			t.Fatalf("attempt %d: calls=%d err=%v retry=%v", want, calls, err, bco.RetryInstall(err, none))
		}
	}

	if b, _ := os.ReadFile(marker); string(b) != markerSum(t, image)+" 5\n" {
		t.Fatalf("marker after five failures: %q", b)
	}
	// Our own app came back (an older image): the failure is not retried.
	if bco.RetryInstall(errCutOff, func() bool { return true }) {
		t.Fatal("retry while the own app carries the LAN")
	}

	// A marker from before the count, BCO in its loader: tried again, and a success sticks.
	err = os.WriteFile(marker, []byte(markerSum(t, image)+"\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	succeed := func(context.Context, []byte) (string, error) {
		calls++

		return "link-2", nil
	}

	flashed, err := autoInstall(image, marker, none, succeed)
	if err != nil || !flashed || calls != 6 {
		t.Fatalf("old marker: calls=%d flashed=%v err=%v", calls, flashed, err)
	}

	if b, _ := os.ReadFile(marker); string(b) != markerSum(t, image)+" ok\n" {
		t.Fatalf("marker after the success: %q", b)
	}
}

func TestRetryDelayBacksOffToAnHour(t *testing.T) {
	t.Parallel()

	for n, want := range map[int]time.Duration{
		1: 5 * time.Minute, 2: 10 * time.Minute, 3: 20 * time.Minute,
		4: 40 * time.Minute, 5: time.Hour, 50: time.Hour,
	} {
		if got := bco.RetryDelay(n); got != want {
			t.Errorf("RetryDelay(%d) = %s, want %s", n, got, want)
		}
	}
}

func markerSum(t *testing.T, image string) string {
	t.Helper()

	b, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}

// RC row 758: a trial boot whose new BCO app never brought up its link wrote the same image
// again and again, about three times per boot, until the trial guard rebooted. An image the
// bootloader confirmed as written is not written again while the trial guard answers for
// it; unguarded, or after a flash that genuinely failed, it still is.
func TestAutoInstallLeavesWrittenImageToTheGuard(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	image, marker := filepath.Join(dir, "app.bcd"), filepath.Join(dir, "nv", "bco-image")

	err := os.WriteFile(image, []byte("own image"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	none := func() bool { return false }
	calls := 0
	hung := func(context.Context, []byte) (string, error) {
		calls++

		return "", fmt.Errorf("%w: BCO: no \"netcard up\"", bco.ErrAppNotUp)
	}
	install := func(guarded bool) error {
		_, ierr := bco.AutoInstall(context.Background(), image, marker, none, hung,
			func() bool { return guarded }, io.Discard)
		if ierr != nil {
			return fmt.Errorf("AutoInstall: %w", ierr)
		}

		return nil
	}

	// The first boot writes it once; the app hangs.
	err = install(true)
	if !errors.Is(err, bco.ErrAppNotUp) || calls != 1 {
		t.Fatalf("first install: calls=%d err=%v", calls, err)
	}

	if b, _ := os.ReadFile(marker); string(b) != markerSum(t, image)+" written\n" {
		t.Fatalf("marker after a written image: %q", b)
	}
	// Retries on this trial boot and the next ones leave the flash alone.
	for range 3 {
		err = install(true)
		if !errors.Is(err, bco.ErrAppNotUp) || calls != 1 {
			t.Fatalf("guarded retry wrote the image again: calls=%d err=%v", calls, err)
		}
	}
	// No guard (a confirmed slot, or a boot U-Boot does not count): written again.
	err = install(false)
	if !errors.Is(err, bco.ErrAppNotUp) || calls != 2 {
		t.Fatalf("unguarded retry: calls=%d err=%v", calls, err)
	}

	// A flash that failed before the write was confirmed is still retried while guarded.
	err = os.WriteFile(marker, []byte(markerSum(t, image)+" 1\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	cut := func(context.Context, []byte) (string, error) {
		calls++

		return "", errCutOff
	}

	_, err = bco.AutoInstall(context.Background(), image, marker, none, cut, func() bool { return true }, io.Discard)
	if !errors.Is(err, errCutOff) || calls != 3 || !bco.RetryInstall(err, none) {
		t.Fatalf("failed flash while guarded: calls=%d err=%v", calls, err)
	}
}

// A " written" marker whose app runs after all (it came up late, or a shutdown cut the
// flash short after the write) becomes " ok", so that losing the app later installs the
// image again even on a guarded boot.
func TestAutoInstallPromotesWrittenWhenTheAppRuns(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	image, marker := filepath.Join(dir, "app.bcd"), filepath.Join(dir, "bco-image")

	err := os.WriteFile(image, []byte("own image"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	for _, note := range []string{" written", " dead"} {
		err = os.WriteFile(marker, []byte(markerSum(t, image)+note+"\n"), 0o644)
		if err != nil {
			t.Fatal(err)
		}

		never := func(context.Context, []byte) (string, error) {
			t.Fatal("flashed while the own app runs")

			return "", errNoBCO
		}

		flashed, ierr := bco.AutoInstall(context.Background(), image, marker, func() bool { return true }, never,
			func() bool { return true }, io.Discard)
		if flashed || ierr != nil {
			t.Fatalf("%s: flashed=%v err=%v", note, flashed, ierr)
		}

		if b, _ := os.ReadFile(marker); string(b) != markerSum(t, image)+" ok\n" {
			t.Fatalf("%s: marker %q, want ok", note, b)
		}
	}
}

// An app the BCO's loader refuses (ErrAppDead) gets one more write, also on a guarded
// boot, in case one flash cell was bad; refused again, it is left to the trial guard.
func TestAutoInstallRewritesARefusedAppOnce(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	image, marker := filepath.Join(dir, "app.bcd"), filepath.Join(dir, "bco-image")

	err := os.WriteFile(image, []byte("own image"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	none, guarded := func() bool { return false }, func() bool { return true }
	calls := 0
	refused := func(context.Context, []byte) (string, error) {
		calls++

		return "", fmt.Errorf("%w: %w", bco.ErrAppNotUp, bco.ErrAppDead)
	}
	install := func() error {
		_, ierr := bco.AutoInstall(context.Background(), image, marker, none, refused, guarded, io.Discard)
		if ierr != nil {
			return fmt.Errorf("AutoInstall: %w", ierr)
		}

		return nil
	}

	err = install()
	if errors.Is(err, bco.ErrAppNotUp) || !errors.Is(err, bco.ErrAppDead) || !bco.RetryInstall(err, none) ||
		calls != 1 {
		t.Fatalf("first refusal: calls=%d err=%v", calls, err)
	}

	if b, _ := os.ReadFile(marker); string(b) != markerSum(t, image)+" dead\n" {
		t.Fatalf("marker after the first refusal: %q", b)
	}

	err = install()
	if !errors.Is(err, bco.ErrAppNotUp) || calls != 2 {
		t.Fatalf("second refusal: calls=%d err=%v", calls, err)
	}

	if b, _ := os.ReadFile(marker); string(b) != markerSum(t, image)+" written\n" {
		t.Fatalf("marker after the second refusal: %q", b)
	}

	err = install()
	if !errors.Is(err, bco.ErrAppNotUp) || calls != 2 {
		t.Fatalf("third try wrote again: calls=%d err=%v", calls, err)
	}
}
