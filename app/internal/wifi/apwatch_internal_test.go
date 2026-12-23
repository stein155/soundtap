// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wifi

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// lockedBuf is a log a test reads while the watch writes it.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.Write(p) //nolint:wrapcheck // a bytes.Buffer
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.String()
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	// Whole or not at all, as sysfs gives it: the watch may read at any moment.
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = os.WriteFile(path+".new", []byte(content), 0o644)
	}

	if err == nil {
		err = os.Rename(path+".new", path)
	}

	if err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}

		time.Sleep(2 * time.Millisecond)
	}
}

// The ST20's setup AP in the log: its first beacon once, with the time since it started; its
// state when it changes, not when only a client's silence grows; each client by the end of its
// address; and nothing more once the AP is gone.
func TestSetupAPStateIsLoggedWhenItChanges(t *testing.T) {
	t.Parallel()

	// A fake clock: the watch runs every look before time moves on, so the pauses below
	// cannot end while it is still halfway through a look on a loaded runner.
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		paths := DefaultPaths()
		paths.SysNet, paths.State = filepath.Join(dir, "net"), filepath.Join(dir, "st")
		apFile := filepath.Join(paths.SysNet, "bcolink0", "bco", "ap")
		writeFile(t, filepath.Join(paths.SysNet, "wlan1", "statistics", "rx_packets"), "12\n")
		writeFile(t, apFile, "up 1\nbeacons 0\nprobes 0\n")
		writeFile(t, filepath.Join(paths.State, "setup-ap"), "")

		var out lockedBuf

		timing := DefaultTiming()
		timing.APWatch = 2 * time.Millisecond
		mgr := New(Config{
			Conf: "", Baked: "", STA: "", AP: "", Variant: "spotty", Paths: paths, Timing: timing, Sys: nil,
			Hostname: nil, SetupSSID: nil, Ready: nil, Joined: nil, Problem: nil, RegulatoryProblem: nil,
			RadioBusy: nil, RadioHeard: nil, Log: slog.New(slog.NewTextHandler(&out, nil)),
		})

		mgr.watchAP(t.Context(), time.Now(), mgr.readAPState())
		waitFor(t, "the first status", func() bool { return strings.Contains(out.String(), "setup AP status") })

		if s := out.String(); !strings.Contains(s, "wlan1_rx_packets=12") || !strings.Contains(s, "beacons=0") ||
			strings.Contains(s, "beaconing") {
			t.Fatalf("first look:\n%s", s)
		}

		client := "client 02:99:88:77:66:55 dozing 1 held 2 idle_ms %s rx_data 3 rx_null 4 tx_ok 5 tx_failed 0\n"
		groups := "tx_failed_beacon/probe_resp/other 3/1/0\ncore_to_us_rts/ack/probe/null/data/other 0/12/3/40/2/0\n" +
			"core_odd 1/x\n"
		writeFile(t, apFile, "up 1\nbeacons 7\nfirst_beacon_ms 4\nprobes 2\ncore_filter_missed 9\n"+
			"core_ack_last 0x8090b\n"+groups+strings.Replace(client, "%s", "100", 1))
		waitFor(t, "the client", func() bool { return strings.Contains(out.String(), "setup AP client") })

		logged := out.String()
		if strings.Count(logged, "setup AP beaconing") != 1 || !strings.Contains(logged, "first_beacon_ms=4") {
			t.Fatalf("beaconing not logged once:\n%s", logged)
		}

		if !strings.Contains(logged, "client=…77:66:55 dozing=1 held=2 idle_ms=100 rx_data=3") ||
			strings.Contains(logged, "02:99:88") || !strings.Contains(logged, "core_filter_missed=9") ||
			!strings.Contains(logged, "core_ack_last=0x8090b") {
			t.Fatalf("client line:\n%s", logged)
		}

		// a group stays one field, as it reads; a value that is no group is no counter
		if !strings.Contains(logged, "tx_failed_beacon/probe_resp/other=3/1/0") ||
			!strings.Contains(logged, "core_to_us_rts/ack/probe/null/data/other=0/12/3/40/2/0") ||
			strings.Contains(logged, "core_odd") {
			t.Fatalf("groups:\n%s", logged)
		}

		// only the client's silence grows: no new lines
		statuses := strings.Count(logged, "setup AP status")

		writeFile(t, apFile, "up 1\nbeacons 7\nfirst_beacon_ms 4\nprobes 2\ncore_filter_missed 9\n"+
			"core_ack_last 0x8090b\n"+groups+strings.Replace(client, "%s", "9000", 1))
		time.Sleep(30 * time.Millisecond)

		if got := strings.Count(out.String(), "setup AP status"); got != statuses {
			t.Fatalf("logged again for idle time only: %d status lines, want %d", got, statuses)
		}

		// the AP is gone: the watch ends
		_ = os.Remove(filepath.Join(paths.State, "setup-ap"))

		time.Sleep(10 * time.Millisecond)

		lines := strings.Count(out.String(), "\n")

		writeFile(t, apFile, "up 0\nbeacons 0\n")
		time.Sleep(30 * time.Millisecond)

		if got := strings.Count(out.String(), "\n"); got != lines {
			t.Fatalf("logged after the AP was gone:\n%s", out.String())
		}
	})
}

// Beacons, probes and the core's counters move on every look: alone they log once a minute,
// while a phone joining, leaving or sending data logs at once.
func TestSetupAPCountersAloneLogOnceAMinute(t *testing.T) {
	t.Parallel()

	for _, tcase := range []struct {
		event, changed bool
		since          time.Duration
		want           bool
	}{
		{false, false, time.Hour, false},
		{false, true, 30 * time.Second, false},
		{false, true, time.Minute, true},
		{true, false, 0, true},
		{true, true, time.Second, true},
	} {
		if got := worthLogging(tcase.event, tcase.changed, tcase.since, time.Minute); got != tcase.want {
			t.Errorf("event %v, changed %v, %s since: %v, want %v",
				tcase.event, tcase.changed, tcase.since, got, tcase.want)
		}
	}

	look := apState{
		names:   []string{"beacons", "wlan1_rx_packets"},
		values:  map[string]uint64{"beacons": 7, "wlan1_rx_packets": 1},
		groups:  map[string]string{},
		clients: [][]string{{"client", "02:99:88:77:66:55", "dozing", "1", "rx_data", "3", "rx_null", "9"}},
	}
	before := look.eventKey()

	look.values["beacons"], look.clients[0][3], look.clients[0][7] = 8, "0", "12"
	if look.eventKey() != before {
		t.Error("beacons, dozing and null-data count as a phone's doing")
	}

	look.clients[0][5] = "4"
	if look.eventKey() == before {
		t.Error("a data frame from the phone does not count")
	}
}

func TestShortMACKeepsTheLastThreeOctets(t *testing.T) {
	t.Parallel()

	if got := shortMAC("02:99:88:77:66:55"); got != "…77:66:55" {
		t.Fatalf("shortMAC = %q", got)
	}

	if got := shortMAC("odd"); got != "odd" {
		t.Fatalf("shortMAC(odd) = %q", got)
	}
}

// The ST20's setup AP status lines of 2026-12-23: a healthy radio's first look, and the deaf
// one's after the drop, both about 12 s into beaconing.
const (
	healthyAPLook = "wlan1_rx_packets=0 wlan1_tx_packets=57 wlan1_rx_dropped=0 wlan1_tx_dropped=0 up=1 " +
		"probes=40 rx=40 tx_ok=1938 tx_failed=7 tx_dropped=0 to_scm=2230 beacons=119 first_beacon_ms=0 " +
		"core_to_us=21 core_filter_missed=4 core_client_data=0"
	deafAPLook = "wlan1_rx_packets=0 wlan1_tx_packets=74 wlan1_rx_dropped=0 wlan1_tx_dropped=0 up=1 " +
		"probes=0 rx=0 tx_ok=3293 tx_failed=25 tx_dropped=0 to_scm=4659 beacons=120 first_beacon_ms=0 " +
		"core_to_us=0 core_filter_missed=0 core_client_data=0"
)

// stateFromLog is the look a "setup AP status" line logged.
func stateFromLog(line string) apState {
	state := apState{names: nil, values: map[string]uint64{}, groups: map[string]string{}, clients: nil}

	for field := range strings.FieldsSeq(line) {
		name, value, _ := strings.Cut(field, "=")

		v, err := strconv.ParseUint(value, 0, 64)
		if err == nil {
			state.add(name, v)
		}
	}

	return state
}

func TestJudgeAPByWhatItReceived(t *testing.T) {
	t.Parallel()

	healthy, deaf := stateFromLog(healthyAPLook), stateFromLog(deafAPLook)
	fresh := stateFromLog("up=1 probes=0 rx=0 beacons=0")
	stale := stateFromLog("up=1 probes=40 rx=40 beacons=300")
	unread := stateFromLog("")

	for _, tcase := range []struct {
		name       string
		base, look *apState
		networks   int
		beaconing  time.Duration
		want       apVerdict
	}{
		{"healthy at its first look", &fresh, &healthy, 0, 12 * time.Second, apHeard},
		{"deaf, but only 12 s in", &fresh, &deaf, 0, 12 * time.Second, apUndecided},
		{"deaf for 30 s", &fresh, &deaf, 0, apDeafAfter, apDeaf},
		{"an earlier AP's probes", &healthy, &stale, 0, apDeafAfter, apDeaf},
		{"a base that could not be read", &unread, &stale, 0, apDeafAfter, apDeaf},
		{"quiet, after a scan that found networks", &fresh, &deaf, 12, apDeafAfter, apHeard},
		{"no beacon yet", &fresh, &fresh, 12, time.Minute, apUndecided},
	} {
		if got := judgeAP(tcase.base, tcase.look, tcase.networks, tcase.beaconing); got != tcase.want {
			t.Errorf("%s: %d, want %d", tcase.name, got, tcase.want)
		}
	}
}

// A setup AP that beacons and receives nothing new for apDeafAfter, after a setup scan that
// found nothing, reports a deaf radio, once; one that hears a probe, or whose scan found
// networks, reports a radio that hears. The deaf one is taken down; the one that hears is marked
// up for the panel. An AP without the BCO's counters reports nothing: openAP marked it up as
// hostapd came.
func TestSetupAPReportsWhatTheRadioHears(t *testing.T) {
	t.Parallel()

	const (
		zero    = "up 1\nbeacons 0\nprobes 0\nrx 0\n"
		deaf    = "up 1\nbeacons 120\nprobes 0\nrx 0\n"
		earlier = "up 1\nbeacons 0\nprobes 40\nrx 40\n"   // an earlier AP's probes, at this one's start
		stale   = "up 1\nbeacons 120\nprobes 40\nrx 40\n" // and nothing more
	)

	for _, tcase := range []struct {
		name, start, look, scan string
		want                    []bool
		up, restart             bool
	}{
		{"deaf", zero, deaf, "", []bool{false}, false, true},
		{"healthy", zero, "up 1\nbeacons 119\nprobes 40\nrx 40\n", "", []bool{true}, true, false},
		{"an earlier AP's probes", earlier, stale, "", []bool{false}, false, true},
		{"quiet room", zero, deaf, "BSS 02:11:22:33:44:55(on wlan0)\n\tfreq: 2412\n", []bool{true}, true, false},
		{"no BCO counters", "", "", "", nil, false, false},
	} {
		t.Run(tcase.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				dir := t.TempDir()
				paths := DefaultPaths()
				paths.SysNet, paths.State = filepath.Join(dir, "net"), filepath.Join(dir, "st")
				paths.ScanCache = filepath.Join(dir, "scan")
				writeFile(t, filepath.Join(paths.SysNet, "wlan1", "statistics", "rx_packets"), "0\n")
				writeFile(t, filepath.Join(paths.State, "setup-ap"), "")
				writeFile(t, paths.ScanCache, tcase.scan)

				apFile := filepath.Join(paths.SysNet, "bcolink0", "bco", "ap")
				if tcase.start != "" {
					writeFile(t, apFile, tcase.start)
				}

				var (
					mu    sync.Mutex
					heard []bool
				)

				mgr := New(Config{
					Conf: "", Baked: "", STA: "", AP: "", Variant: "spotty", Paths: paths, Timing: DefaultTiming(),
					Sys: nil, Hostname: nil, SetupSSID: nil, Ready: nil, Joined: nil, Problem: nil,
					RegulatoryProblem: nil, RadioBusy: nil, Log: slog.New(slog.DiscardHandler),
					RadioHeard: func(h bool) { mu.Lock(); heard = append(heard, h); mu.Unlock() },
				})

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				mgr.watchAP(ctx, time.Now(), mgr.readAPState())

				if tcase.look != "" {
					writeFile(t, apFile, tcase.look)
				}

				time.Sleep(time.Minute)

				if tcase.look != "" {
					// What the radio does after its verdict is reported no more.
					writeFile(t, apFile, "up 1\nbeacons 900\nprobes 99\nrx 99\n")
				}

				time.Sleep(time.Minute)
				cancel()
				synctest.Wait()

				mu.Lock()
				defer mu.Unlock()

				if !slices.Equal(heard, tcase.want) {
					t.Fatalf("reported %v, want %v", heard, tcase.want)
				}

				if up := exists(filepath.Join(paths.State, setupAPUp)); up != tcase.up {
					t.Fatalf("marked up %v, want %v", up, tcase.up)
				}

				if next, asked := mgr.take(); asked != tcase.restart || asked && next != kindRestart {
					t.Fatalf("asked for %v (%v), want a restart %v", next, asked, tcase.restart)
				}
			})
		})
	}
}
