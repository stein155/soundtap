// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"slices"
	"testing"

	"github.com/stein155/soundtap/app/internal/hw/battery"
)

// healthy is a flashed speaker on Wi-Fi with nothing wrong.
func healthy() checkFacts {
	return checkFacts{wifiSignal: "good", firmware: true, clockSet: true, known: true, updatable: true}
}

// find is the check id in list, and whether it is there.
func find(list []check, id string) (check, bool) {
	i := slices.IndexFunc(list, func(c check) bool { return c.ID == id })
	if i < 0 {
		return check{}, false
	}

	return list[i], true
}

func TestChecksHealthySpeakerPassesAll(t *testing.T) {
	t.Parallel()

	got := decideChecks(new(healthy()))
	for _, c := range got {
		if c.Status != checkOK || c.Action != "" {
			t.Errorf("%s = %+v on a healthy speaker", c.ID, c)
		}
	}

	for _, id := range []string{"wifi", "clock", "update", "storage", "space", "memory", "amp", "restarts", "fault"} {
		if _, ok := find(got, id); !ok {
			t.Errorf("no %s check", id)
		}
	}

	if _, ok := find(got, "battery"); ok {
		t.Error("a battery check on a speaker without one")
	}
}

// One case per check: the fact that trips it, and what it then says.
func TestChecksEach(t *testing.T) {
	t.Parallel()

	cases := []struct {
		id, status, action string
		trip               func(*checkFacts)
	}{
		{"wifi", checkWarn, actWifi, func(f *checkFacts) { f.wifiSignal = "poor" }},
		{"clock", checkWarn, actWifi, func(f *checkFacts) { f.clockSet = false }},
		{"update", checkWarn, actUpdate, func(f *checkFacts) { f.newer = true }},
		{"storage", checkFail, actSupport, func(f *checkFacts) { f.volatile = true }},
		{"space", checkWarn, actSupport, func(f *checkFacts) { f.diskLow = true }},
		{"memory", checkWarn, actRestart, func(f *checkFacts) { f.memLow = true }},
		{"amp", checkFail, actRestart, func(f *checkFacts) { f.ampFault = true }},
		{"battery", checkFail, actSupport, func(f *checkFacts) { f.battery = &battery.Status{} }},
		{"battery", checkFail, actSupport, func(f *checkFacts) {
			f.battery = &battery.Status{Present: true, Fault: 2}
		}},
		{"battery-low", checkWarn, "", func(f *checkFacts) { f.battery = &battery.Status{Present: true, Low: true} }},
		{"restarts", checkWarn, actSupport, func(f *checkFacts) { f.restarts = 2 }},
		{"spotify", checkWarn, actRestart, func(f *checkFacts) { f.resting = []string{"librespot"} }},
		{"airplay", checkWarn, actRestart, func(f *checkFacts) { f.resting = []string{"nqptp", "shairport-sync"} }},
		{"multiroom", checkWarn, actRestart, func(f *checkFacts) { f.resting = []string{"snapclient"} }},
		{"service", checkWarn, actRestart, func(f *checkFacts) { f.resting = []string{"ffmpeg"} }},
		{"fault", checkWarn, actSupport, func(f *checkFacts) { f.problems = 1 }},
	}
	for _, tcase := range cases {
		facts := healthy()
		tcase.trip(&facts)
		got := decideChecks(&facts)

		c, ok := find(got, tcase.id)
		if !ok || c.Status != tcase.status || c.Action != tcase.action {
			t.Errorf("%s: got %+v (found %v), want %s with action %q", tcase.id, c, ok, tcase.status, tcase.action)
		}

		if got[0].ID != tcase.id {
			t.Errorf("%s: first is %s, want the tripped check first", tcase.id, got[0].ID)
		}

		// One daemon check per kind, however many of its daemons rest.
		if n := len(slices.DeleteFunc(slices.Clone(got), func(x check) bool { return x.ID != tcase.id })); n != 1 {
			t.Errorf("%s: %d lines, want 1", tcase.id, n)
		}
	}
}

// What does not apply to a speaker is not listed: no Wi-Fi line on Ethernet, no clock or update
// line off a flashed speaker, no update line while the release list did not answer, no low
// battery line beside a failed battery.
func TestChecksLeaveOutWhatDoesNotApply(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		edit func(*checkFacts)
		gone []string
	}{
		{"ethernet", func(f *checkFacts) { f.wifiSignal = "" }, []string{"wifi"}},
		{"not flashed", func(f *checkFacts) { f.firmware, f.updatable = false, false }, []string{
			"clock", "update", "space",
		}},
		{"no release list", func(f *checkFacts) { f.known = false }, []string{"update"}},
		{"battery fault", func(f *checkFacts) {
			f.battery = &battery.Status{Present: true, Fault: 1, Low: true}
		}, []string{"battery-low"}},
	}
	for _, tcase := range cases {
		facts := healthy()
		tcase.edit(&facts)

		for _, id := range tcase.gone {
			if c, ok := find(decideChecks(&facts), id); ok {
				t.Errorf("%s: %+v listed", tcase.name, c)
			}
		}
	}
}
