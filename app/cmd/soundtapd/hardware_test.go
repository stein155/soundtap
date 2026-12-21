// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/hw"
)

// Errors the tests below give the hardware checks.
var (
	errModelNotSetInTest  = errors.New("MODEL is not set")
	errModelUnknownInTest = errors.New("unknown")
)

// An unidentified model leaves the API up but turns every hardware path off, and says
// so in /api/health.
//
//nolint:paralleltest // swaps package variables other tests read: boardErr
func TestRefuseUnknownHardware(t *testing.T) {
	t.Cleanup(func() { problems.clear("model") })

	var opt options

	refuseUnknownHardware(nil, &opt, quietLog())

	if opt.noAudio || len(problems.list()) != 0 {
		t.Fatalf("a known model was refused: noAudio=%v problems=%q", opt.noAudio, problems.list())
	}

	refuseUnknownHardware(errModelNotSetInTest, &opt, quietLog())

	if !opt.noAudio {
		t.Fatal("unknown model still drives the audio side")
	}

	if got := problems.list(); len(got) != 1 || !strings.Contains(got[0], "MODEL is not set") {
		t.Fatalf("problems = %q", got)
	}

	oldErr := boardErr
	boardErr = errModelUnknownInTest

	t.Cleanup(func() { boardErr = oldErr })

	if got := displayPath(); got != "" {
		t.Fatalf("displayPath = %q on an unknown model, want none", got)
	}
}

func TestEnvDefault(t *testing.T) {
	t.Setenv("SOUNDTAP_TEST_PATH", "/override")

	if got := envDefault("SOUNDTAP_TEST_PATH", "/default"); got != "/override" {
		t.Fatalf("envDefault = %q", got)
	}
}

// A parked amplifier stays off: ampLines.power refuses to power it up, and a restarted
// soundtapd finds the marker and parks it again, health warning included. Both watches
// park through parkAmp: a fault that will not clear, and DC on the outputs.
//
//nolint:paralleltest // swaps package variables other tests read: amplifier, ampParkedMarker
func TestParkedAmpStaysOffAcrossRestart(t *testing.T) {
	checkParkSurvivesRestart(t, "ampfault", "amp fault would not clear")
	checkParkSurvivesRestart(t, "dcoffset", "DC offset on the amplifier outputs")
}

func checkParkSurvivesRestart(t *testing.T, subject, reason string) {
	t.Helper()

	dir := t.TempDir()
	mute, power := filepath.Join(dir, "mute"), filepath.Join(dir, "power")

	for _, line := range []string{mute, power} {
		err := os.WriteFile(line, []byte("0"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	oldAmp, oldMarker := amplifier, ampParkedMarker
	amplifier, ampParkedMarker = hw.NewAmp("test", mute, power), filepath.Join(dir, "amp-parked")

	defer func() {
		amplifier, ampParkedMarker = oldAmp, oldMarker

		ampParked.Store(false)
		problems.clear(subject)
	}()

	log := quietLog()
	level := func() string {
		raw, _ := os.ReadFile(power)

		return string(raw)
	}

	if !ampLines.power(true, log) || level() != "1" {
		t.Fatalf("amp power = %q before the park, want 1", level())
	}

	parkAmp(subject, reason, log)
	ampLines.power(true, log)

	if level() != "0" {
		t.Fatalf("amp power = %q after the park, want 0", level())
	}

	// A restarted soundtapd: nothing in memory, the marker on tmpfs.
	ampParked.Store(false)
	problems.clear(subject)

	amplifier = hw.NewAmp("test", mute, power)

	restoreAmpPark(log)
	ampLines.power(true, log)

	if level() != "0" || !ampFaulted() {
		t.Fatalf("after a restart: amp power = %q, faulted = %v; want 0, true", level(), ampFaulted())
	}

	if got := problems.list(); len(got) != 1 || !strings.Contains(got[0], reason) {
		t.Fatalf("problems = %q", got)
	}
}
