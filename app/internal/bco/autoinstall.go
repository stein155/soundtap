// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
)

// The marker file: "<sha256> <attempts>", "<sha256> dead", "<sha256> written" or
// "<sha256> ok", and its modes.
const (
	markerFields  = 2
	markerDirMode = 0o755
	markerMode    = 0o644
)

// firstRetryDelay is RetryDelay's first wait; each later one doubles, up to an hour.
const firstRetryDelay = 5 * time.Minute

// AutoInstall flashes the BCO image the OS ships (ADR 0031) when it differs from the last one
// this speaker tried, recorded in marker as "<sha256> <attempts>". The marker is written
// before the flash. It makes one attempt per call; the caller decides about another
// (RetryInstall). An image that failed is left alone while the BCO still runs our app,
// because the LAN runs through it, and tried again when it runs no app of ours (cut off
// after the erase, or still stock), on this boot and later ones, without a limit: without
// our app the ST20 has no network at all. A flash that worked is marked " ok"; if
// ownApp then says the BCO no longer runs it (stock was flashed back in the meantime), the
// image is installed again.
//
// A flash the bootloader confirmed as written whose app then did not come up
// (ErrAppNotUp) is marked " written". An app the BCO's loader refused (ErrAppDead, a
// checksum that failed) is first marked " dead" and written once more, so that a one-off
// fault in a flash cell gets its second write; refused again, it counts as written. While
// guarded says that something else answers for a written image (on the ST20, the trial
// guard of a boot U-Boot counts), that image is not written again, on this boot or a later
// one: AutoInstall returns ErrAppNotUp without a flash. Unguarded, it is tried again like
// a failed flash, the speaker's only way back to a network. A nil guarded is never
// guarded.
//
// The image is trusted because it came with the signed OS, not because it is on the
// allowlist. The bool says whether the BCO now runs a newly written image.
func AutoInstall(
	ctx context.Context, image, marker string, ownApp func() bool,
	flash func(context.Context, []byte) (string, error), guarded func() bool, log io.Writer,
) (bool, error) {
	img, err := os.ReadFile(image)
	if err != nil {
		return false, fmt.Errorf("read the BCO image: %w", err)
	}

	sum := sha256.Sum256(img)
	want := hex.EncodeToString(sum[:])

	state := readMarker(marker, want)

	again, err := state.flashAgain(marker, want, ownApp, guarded, log)
	if !again {
		return false, err
	}

	tried := state.attempts

	err = os.MkdirAll(filepath.Dir(marker), markerDirMode)
	if err != nil {
		return false, fmt.Errorf("BCO image marker: %w", err)
	}

	err = AllowImage(img, want)
	if err != nil {
		return false, err
	}

	tried++

	err = atomicjson.WriteFile(marker, []byte(fmt.Sprintf("%s %d\n", want, tried)), markerMode)
	if err != nil {
		return false, fmt.Errorf("BCO image marker: %w", err)
	}

	fmt.Fprintf(log, "[bco] installing the OS's BCO image %s (attempt %d)\n", want[:16], tried)

	ver, err := flash(ctx, img)
	if err != nil {
		return false, failedFlash(marker, want, state, err, log)
	}

	fmt.Fprintf(log, "[bco] BCO runs %s\n", ver)

	err = atomicjson.WriteFile(marker, []byte(want+" ok\n"), markerMode)
	if err != nil {
		return true, fmt.Errorf("BCO image marker: %w", err)
	}

	return true, nil
}

// markerState is what the marker records about one image.
type markerState struct {
	installed bool // flashed and marked " ok"
	written   bool // written, but its app did not come up: marked " written"
	dead      bool // written once, and the loader refused the app: marked " dead"
	tried     bool // flashed before without success
	attempts  int  // how often, when tried; 0 otherwise
}

// flashAgain says whether AutoInstall writes the image whose sha256 is want, given what
// the marker records about it, and why not when that is an error. A written image whose
// app runs after all (it came up late, or the flash was cut short by a shutdown after the
// write) is marked " ok", so that a later loss of the app is installed again.
func (s markerState) flashAgain(
	marker, want string, ownApp, guarded func() bool, log io.Writer,
) (bool, error) {
	if (s.written || s.dead) && ownApp() {
		err := atomicjson.WriteFile(marker, []byte(want+" ok\n"), markerMode)
		if err != nil {
			return false, fmt.Errorf("BCO image marker: %w", err)
		}

		return false, nil
	}

	switch {
	case s.installed:
		if ownApp() {
			return false, nil
		}

		fmt.Fprint(log, "[bco] BCO no longer runs the own app\n")
	case s.tried:
		if ownApp() {
			return false, nil
		}

		fmt.Fprintf(log, "[bco] BCO runs no own app after %d failed flash(es); trying again\n", s.attempts)
	case s.dead:
		fmt.Fprint(log, "[bco] the BCO refused the app once; writing it again\n")
	case s.written:
		if guarded != nil && guarded() {
			return false, fmt.Errorf("BCO image %s already written: %w", want[:16], ErrAppNotUp)
		}

		fmt.Fprint(log, "[bco] BCO runs no own app after its image was written; writing it again\n")
	default:
		// Never tried, or another image: install it.
	}

	return true, nil
}

// failedFlash records in marker what a flash that failed with err left, and returns the
// error AutoInstall reports. before is what the marker said before the flash.
func failedFlash(marker, want string, before markerState, err error, log io.Writer) error {
	note := ""

	switch {
	case errors.Is(err, ErrAppDead) && !before.dead:
		// Not ErrAppNotUp yet: the image gets one more write.
		note, err = " dead", ErrAppDead
	case errors.Is(err, ErrAppNotUp):
		note = " written"
	default:
		// Not written: the marker keeps the attempt count.
	}

	if note != "" {
		merr := atomicjson.WriteFile(marker, []byte(want+note+"\n"), markerMode)
		if merr != nil {
			fmt.Fprintf(log, "[bco] BCO image marker: %v\n", merr)
		}
	}

	return fmt.Errorf("BCO image %s: %w", want[:16], err)
}

// readMarker reads marker for the image whose sha256 is want. A missing marker, or one
// for another image, means never tried.
func readMarker(marker, want string) markerState {
	b, _ := os.ReadFile(marker)
	fields := strings.Fields(string(b))

	switch {
	case len(fields) == markerFields && fields[0] == want && fields[1] == "ok":
		return markerState{installed: true, written: false, dead: false, tried: false, attempts: 0}
	case len(fields) == markerFields && fields[0] == want && fields[1] == "written":
		return markerState{installed: false, written: true, dead: false, tried: false, attempts: 0}
	case len(fields) == markerFields && fields[0] == want && fields[1] == "dead":
		return markerState{installed: false, written: false, dead: true, tried: false, attempts: 0}
	case len(fields) >= 1 && fields[0] == want:
		attempts := 1 // a marker from before the count

		if len(fields) == markerFields {
			count, err := strconv.Atoi(fields[1])
			if err == nil {
				attempts = count
			}
		}

		return markerState{installed: false, written: false, dead: false, tried: true, attempts: attempts}
	default:
		return markerState{installed: false, written: false, dead: false, tried: false, attempts: 0}
	}
}

// RetryInstall says whether a failed AutoInstall is tried again: only while the BCO runs no
// app of ours, and so the speaker has no network to lose.
func RetryInstall(err error, ownApp func() bool) bool { return err != nil && !ownApp() }

// RetryDelay is the wait before the nth retry of a failed install (n from 1): 5 minutes,
// doubling up to an hour, so a BCO that keeps failing is not erased every few minutes.
func RetryDelay(n int) time.Duration {
	d := firstRetryDelay
	for i := 1; i < n && d < time.Hour; i++ {
		d *= 2
	}

	return min(d, time.Hour)
}
