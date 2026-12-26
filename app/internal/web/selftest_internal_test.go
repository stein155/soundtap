// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// fine is a speaker on Wi-Fi with Bluetooth, Spotify, AirPlay and Snapcast all up.
func fine() selfTestFacts {
	return selfTestFacts{
		checkFacts: checkFacts{firmware: true, clockSet: true},
		audioKnown: true, audioFlows: true, network: "wifi", spotifyOn: true, spotifyUp: true,
		daemons: map[string]bool{
			"librespot": true, "shairport-sync": true, "nqptp": true, "snapserver": true, "snapclient": true,
		},
		bluetooth: true, btUp: true, storesRead: true,
		followedBefore: "kitchen.local", followed: "kitchen.local",
	}
}

func selfStatus(list []check, id string) string {
	i := slices.IndexFunc(list, func(c check) bool { return c.ID == id })
	if i < 0 {
		return "absent"
	}

	return list[i].Status
}

func TestSelfTestAllUp(t *testing.T) {
	t.Parallel()

	got := decideSelfTest(new(fine()))

	ids := make([]string, 0, len(got))

	for _, c := range got {
		ids = append(ids, c.ID)

		if c.Status != checkOK {
			t.Errorf("%s = %s on a speaker with everything up", c.ID, c.Status)
		}
	}

	want := []string{
		"restarts", "amp", "audio", "network", "spotify", "airplay", "bluetooth", "multiroom", "clock", "settings",
		"group",
	}
	if !slices.Equal(ids, want) {
		t.Errorf("checks %v, want %v", ids, want)
	}
}

// Each check fails on its own fact, and the failing ones come first.
func TestSelfTestEachCheckFails(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		id   string
		fail func(*selfTestFacts)
	}{
		{"restarts", func(f *selfTestFacts) { f.restarts = 1 }},
		{"amp", func(f *selfTestFacts) { f.ampFault = true }},
		{"audio", func(f *selfTestFacts) { f.audioFlows = false }},
		{"network", func(f *selfTestFacts) { f.network = "lost" }},
		{"spotify", func(f *selfTestFacts) { f.spotifyUp = false }},
		{"spotify", func(f *selfTestFacts) { f.daemonRestarts = map[string]uint64{"librespot": selfTestRestarts} }},
		{"spotify", func(f *selfTestFacts) { f.resting = []string{"librespot"} }},
		{"airplay", func(f *selfTestFacts) { f.daemons["nqptp"] = false }},
		{"bluetooth", func(f *selfTestFacts) { f.btUp, f.btBefore = false, true }},
		{"multiroom", func(f *selfTestFacts) { f.daemons["snapserver"] = false }},
		{"clock", func(f *selfTestFacts) { f.clockSet = false }},
		{"settings", func(f *selfTestFacts) { f.storesRead = false }},
		{"group", func(f *selfTestFacts) { f.followed = "" }},
	} {
		facts := fine()
		test.fail(&facts)

		got := decideSelfTest(&facts)
		if got[0] != (check{ID: test.id, Status: checkFail}) {
			t.Errorf("%s: first check %+v, want it failed", test.id, got[0])
		}

		for _, c := range got[1:] {
			if c.Status != checkOK {
				t.Errorf("%s broken: %s = %s too", test.id, c.ID, c.Status)
			}
		}
	}
}

// A check that does not apply to the speaker is left out.
func TestSelfTestLeavesOutWhatDoesNotApply(t *testing.T) {
	t.Parallel()

	facts := fine()
	facts.audioKnown = false
	facts.network = ""                        // a cable
	facts.spotifyOn = false                   // switched off by the owner
	facts.daemons = map[string]bool{}         // no AirPlay on this model, no Snapcast
	facts.btUp, facts.btBefore = false, false // an ST20 sold without Bluetooth
	facts.followedBefore = ""
	facts.firmware = false // in development: no NTP clock to judge

	got := decideSelfTest(&facts)
	for _, id := range []string{"audio", "network", "spotify", "airplay", "bluetooth", "multiroom", "clock", "group"} {
		if s := selfStatus(got, id); s != "absent" {
			t.Errorf("%s = %s, want it left out", id, s)
		}
	}
}

func selfTestAnswer(t *testing.T, srv *Server) *selfTest {
	t.Helper()

	rec := radioDo(t, srv.Handler(), http.MethodGet, "/api/selftest", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/selftest: %d %s", rec.Code, rec.Body)
	}

	var body struct {
		SelfTest *selfTest `json:"selfTest"`
	}

	err := json.Unmarshal(rec.Body.Bytes(), &body)
	if err != nil {
		t.Fatal(err)
	}

	return body.SelfTest
}

// The self-test runs once per version and is kept as seen; a restarted soundtapd on the same
// version does not run it again, and the next version gets a fresh one.
//
//nolint:paralleltest // reads the process-wide counters other tests move
func TestSelfTestOncePerVersionAndShownOnce(t *testing.T) {
	srv, _, dir := radioServer(t)
	versionFile := filepath.Join(dir, "os-version")
	srv.osVersionFile = versionFile
	srv.clockSync = func() bool { return true }

	setVersion := func(v string) {
		t.Helper()

		err := os.WriteFile(versionFile, []byte(v+"\n"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	if got := selfTestAnswer(t, srv); got != nil {
		t.Fatalf("before any self-test: %+v", got)
	}

	rec := radioDo(t, srv.Handler(), http.MethodPost, "/api/selftest/seen", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("seen without a self-test: %d", rec.Code)
	}

	setVersion("0.1.0-alpha.46")

	// Stopped halfway, the short reads are not kept as failures, and the next boot tests it.
	stopped, stop := context.WithCancel(t.Context())
	stop()
	srv.RunSelfTest(stopped, nil)

	if got := selfTestAnswer(t, srv); got != nil {
		t.Fatalf("kept a self-test that was stopped halfway: %+v", got)
	}

	srv.RunSelfTest(t.Context(), nil)

	// Kept as seen: an older app shows an unseen one as a notice.
	first := selfTestAnswer(t, srv)
	if first == nil || first.Version != "0.1.0-alpha.46" || !first.Seen || len(first.Checks) == 0 {
		t.Fatalf("after the self-test: %+v", first)
	}

	rec = radioDo(t, srv.Handler(), http.MethodPost, "/api/selftest/seen", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("seen: %d %s", rec.Code, rec.Body)
	}

	if got := selfTestAnswer(t, srv); got == nil || !got.Seen || !got.At.Equal(first.At) {
		t.Fatalf("after seen: %+v", got)
	}

	// soundtapd restarted on the same version: nothing runs, it stays seen.
	srv.RunSelfTest(t.Context(), nil)

	if got := selfTestAnswer(t, srv); !got.Seen || !got.At.Equal(first.At) {
		t.Errorf("a second run on the same version ran it again: %+v", got)
	}

	setVersion("0.1.0-alpha.47")
	srv.RunSelfTest(t.Context(), func() (uint64, bool) { return 0, false }) // the DAC gets nothing

	next := selfTestAnswer(t, srv)
	if next.Version != "0.1.0-alpha.47" || !next.Seen {
		t.Fatalf("the next version: %+v", next)
	}

	if s := selfStatus(next.Checks, "audio"); s != checkFail {
		t.Errorf("audio = %s with nothing reaching the DAC", s)
	}

	// A pump resting in standby writes nothing by design: audio is left out, not failed.
	setVersion("0.1.0-alpha.48")
	srv.RunSelfTest(t.Context(), func() (uint64, bool) { return 0, true })

	if s := selfStatus(selfTestAnswer(t, srv).Checks, "audio"); s != "absent" {
		t.Errorf("audio = %s while the pump rests", s)
	}

	// The support bundle quotes it.
	if text := radioDo(t, srv.Handler(), http.MethodGet, "/api/debug", "").Body.String(); !strings.Contains(
		text, `"version": "0.1.0-alpha.48"`) {
		t.Error("the support bundle does not quote the self-test")
	}
}

// setupNetBackend is a speaker still on its own setup network.
type setupNetBackend struct{ Backend }

func (setupNetBackend) NetworkInfo(context.Context) (*speaker.Network, error) {
	return &speaker.Network{Type: "wifi", IP: speakerstate.SetupAPAddress}, nil
}

// A speaker on its setup network (a first install from USB) keeps no self-test: it would
// show Wi-Fi and the clock failed once set up. The next boot tests it.
func TestSelfTestWaitsForTheNetwork(t *testing.T) {
	t.Parallel()

	srv, _, _ := radioServerWith(t, func(sp *countingBackend) Backend { return setupNetBackend{sp} })
	srv.RunSelfTest(t.Context(), nil)

	if got := selfTestAnswer(t, srv); got != nil {
		t.Errorf("kept a self-test on the setup network: %+v", got)
	}
}

// Bluetooth that failed at the last self-test is still checked at the next one.
func TestSelfTestKeepsCheckingBluetoothThatFailed(t *testing.T) {
	t.Parallel()

	if !checked([]check{{ID: "bluetooth", Status: checkFail}}, "bluetooth") {
		t.Error("a failed bluetooth check is not remembered as checked")
	}
}
