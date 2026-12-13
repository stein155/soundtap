// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/osapi"
)

// errRebootRefusedInTest stands in for a reboot that fails.
var errRebootRefusedInTest = errors.New("no reboot here")

// An override that outlived the OS it was uploaded to must not start.
func TestCheckOSAPIRefusesOlderOS(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "os-api")

	err := os.WriteFile(path, []byte(strconv.Itoa(osapi.Need()-1)+"\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	if checkOSAPI(path) == nil {
		t.Error("started on an OS below the level this build needs")
	}

	err = os.WriteFile(path, []byte(strconv.Itoa(osapi.Need())+"\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	err = checkOSAPI(path)
	if err != nil {
		t.Errorf("refused a matching OS: %v", err)
	}
}

// The reboot hook saves audio preferences and silences the speaker. It leaves confirmation
// to the next boot: only init.d/soundtap confirms an uploaded app (web/firmware's
// TestRebootLeavesAnUploadOnTrial runs the route).
//
//nolint:paralleltest // changes package-wide state other tests read: amplifier, chordCounting, confirmPending and more
func TestRebootSpeakerSavesBeforeFade(t *testing.T) {
	var order []string

	var life lifecycle

	life.cancel = func() { order = append(order, "cancel") }
	save := func() { order = append(order, "save") }
	fade := func() { order = append(order, "audio off") }

	life.savePrefs.Store(&save)
	life.fadeOut.Store(&fade)

	hook := rebootSpeaker(life.audioOff, func() error {
		order = append(order, "reboot")

		return errRebootRefusedInTest
	})

	err := hook()
	if err == nil || strings.Join(order, ",") != "save,audio off,reboot" {
		t.Fatalf("order %q, err %v", order, err)
	}

	order = nil

	life.shutdown()

	if strings.Join(order, ",") != "save,audio off,cancel" {
		t.Fatalf("shutdown order %q", order)
	}
}
