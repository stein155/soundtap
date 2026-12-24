// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/testexec"
)

func TestLANWatchCyclesOnlyWhenTheLinkIsMissing(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name        string
		upAfter     int // cycles before the link shows up; -1 = never
		wantCycles  int
		wantApplied bool
	}{
		{"up at boot", 0, 0, true},
		{"up after one cycle", 1, 1, true},
		{"never", -1, 2, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			cycles, applied := 0, ""

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			watch := LANWatch{
				Link: func() string {
					if test.upAfter >= 0 && cycles >= test.upAfter {
						return "eth0"
					}

					if !test.wantApplied && cycles == test.wantCycles {
						cancel() // out of cycles: stop deterministically, no wall-clock timer
					}

					return ""
				},
				Cycle: func() error {
					cycles++

					return nil
				},
				Apply: func(n string) error {
					applied = n

					cancel()

					return nil
				},
				Wait:       time.Millisecond,
				Tries:      2,
				Poll:       time.Millisecond,
				UpPoll:     0,
				Log:        slog.New(slog.DiscardHandler),
				Radio:      nil,
				RadioPolls: 0,
				RadioMiss:  0,
				Evidence:   nil,
				Held:       nil,
			}
			watch.Run(ctx)

			if cycles != test.wantCycles || (applied == "eth0") != test.wantApplied {
				t.Fatalf("cycles=%d applied=%q, want %d cycles, applied=%v",
					cycles, applied, test.wantCycles, test.wantApplied)
			}
		})
	}
}

// The warm-reboot case: the link is there, is addressed, drops out later and needs a cycle.
func TestLANWatchCyclesWhenTheLinkIsLostLater(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polls, cycles, applies := 0, 0, 0
	watch := LANWatch{
		Link: func() string {
			polls++
			if polls > 3 && cycles == 0 {
				return "" // lost after a few looks
			}

			return "eth0"
		},
		Cycle: func() error {
			cycles++

			return nil
		},
		Apply: func(string) error {
			applies++
			if applies == 2 {
				cancel()
			}

			return nil
		},
		Wait:       time.Millisecond,
		Tries:      2,
		Poll:       time.Millisecond,
		UpPoll:     0,
		Log:        slog.New(slog.DiscardHandler),
		Radio:      nil,
		RadioPolls: 0,
		RadioMiss:  0,
		Evidence:   nil,
		Held:       nil,
	}
	watch.Run(ctx)

	if cycles != 1 || applies != 2 {
		t.Fatalf("cycles=%d applies=%d, want 1 cycle and 2 applies", cycles, applies)
	}
}

func TestUdhcpcPidOnlyNamesARunningUdhcpc(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "linux" {
		t.Skip("udhcpcPid reads /proc")
	}

	dir := t.TempDir()
	// A sleep renamed to udhcpc stands in for the real one: /proc/<pid>/comm is the file name.
	bin := dir + "/udhcpc"

	sleep, err := os.ReadFile("/bin/sleep")
	if err != nil {
		t.Skip("no /bin/sleep")
	}

	err = testexec.WriteFile(bin, sleep, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), bin, "30")

	err = cmd.Start()
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = cmd.Process.Kill() }() // t.Context's end kills it too

	// Start returns once the child is past exec's point of no return, and the kernel names
	// it after the new file only a little later: on a loaded runner the first read still
	// found the test binary's name (CI 2026-12-20).
	comm := "/proc/" + strconv.Itoa(cmd.Process.Pid) + "/comm"
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		name, _ := os.ReadFile(comm)
		if strings.TrimSpace(string(name)) == "udhcpc" {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the stand-in is still named %q", name)
		}
	}

	write := func(name, body string) string {
		werr := os.WriteFile(dir+"/"+name, []byte(body), 0o644)
		if werr != nil {
			t.Fatal(werr)
		}

		return dir + "/" + name
	}
	for _, test := range []struct {
		pidfile string
		want    int
	}{
		{write("live", strconv.Itoa(cmd.Process.Pid)+"\n"), cmd.Process.Pid},
		{write("other", strconv.Itoa(os.Getpid())+"\n"), 0}, // reused pid: not ours to kill
		{write("dead", "999999999\n"), 0},
		{write("empty", ""), 0},
		{write("init", "1\n"), 0},
		{dir + "/none", 0},
	} {
		if got := udhcpcPid(test.pidfile); got != test.want {
			t.Errorf("udhcpcPid(%s) = %d, want %d", test.pidfile, got, test.want)
		}
	}
}

// While a BCO flash holds the watch, a missing link is expected and must not be answered
// with a power cycle: that aborted the XMODEM transfer.
func TestLANWatchDoesNotCycleDuringAFlash(t *testing.T) {
	t.Parallel()

	cycles, held := 0, 20 // the flash holds for 20 polls; the link returns after it
	link := ""
	watch := LANWatch{
		Link: func() string { return link },
		Cycle: func() error {
			cycles++

			return nil
		},
		Apply:      func(string) error { return nil },
		Wait:       5 * time.Millisecond,
		Tries:      2,
		Poll:       time.Millisecond,
		UpPoll:     0,
		Log:        slog.New(slog.DiscardHandler),
		Radio:      nil,
		RadioPolls: 0,
		RadioMiss:  0,
		Evidence:   nil,
		Held: func() bool {
			held--
			if held <= 0 {
				link = "eth0"
			}

			return held > 0
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if !(*lanRun)(&watch).up(ctx) {
		t.Fatal("link not taken after the flash ended")
	}

	if cycles != 0 {
		t.Fatalf("BCO power-cycled %d times during a flash", cycles)
	}
}

func TestFlashHoldExpires(t *testing.T) {
	t.Parallel()

	path := t.TempDir() + "/bco-flash"

	now := time.Now()
	if flashHeld(path, now) {
		t.Fatal("held without a hold file")
	}

	err := os.WriteFile(path, nil, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	if !flashHeld(path, now) {
		t.Fatal("fresh hold not seen")
	}

	if flashHeld(path, now.Add(flashHoldMax+time.Minute)) {
		t.Fatal("a hold left by a dead flash never expires")
	}
}

// The 2026-10-23 wedge: the USB link stays, the LAN is gone. Three failed checks cycle the
// BCO; a LAN that stays dead after that needs twice as many before the next cycle.
func TestLANWatchCyclesAWedgedRadio(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	checks, cycles, evidence := 0, 0, 0

	var cycledAt []int

	watch := LANWatch{
		Link: func() string { return "wlan0" },
		Cycle: func() error {
			cycles++

			cycledAt = append(cycledAt, checks)

			return nil
		},
		Evidence: func(context.Context) string {
			evidence = cycles + 1

			return ""
		},
		Apply: func(string) error {
			if cycles == 2 {
				cancel()
			}

			return nil
		},
		Radio: func() (bool, bool) {
			checks++

			return false, true
		},
		RadioPolls: 2,
		RadioMiss:  3,
		Wait:       time.Millisecond,
		Tries:      2,
		Poll:       time.Millisecond,
		UpPoll:     0,
		Log:        slog.New(slog.DiscardHandler),
		Held:       nil,
	}
	watch.Run(ctx)

	if len(cycledAt) != 2 || cycledAt[0] != 3 || cycledAt[1] != 9 {
		t.Fatalf("cycled after checks %v, want [3 9]", cycledAt)
	}

	if evidence != 2 {
		t.Fatalf("evidence taken before cycle %d, want it before each cycle", evidence)
	}
}

func TestDefaultGateway(t *testing.T) {
	t.Parallel()

	path := t.TempDir() + "/route"

	route := "Iface\tDestination\tGateway \tFlags\n" +
		"usb0\t0007A8C0\t00000000\t0001\n" +
		"wlan0\t00000000\t010200C0\t0003\n"

	err := os.WriteFile(path, []byte(route), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	if got := defaultGateway(path); got != "192.0.2.1" {
		t.Fatalf("gateway = %q", got)
	}

	if got := defaultGateway(path + ".missing"); got != "" {
		t.Fatalf("missing file gateway = %q", got)
	}
}

func TestUARTLinesDropsBlanksAndJoins(t *testing.T) {
	t.Parallel()

	got := uartLines([]byte("\r\nsup nfree/av0/av3/leak 00000000\r\n\r\nsup core/rx 00120034\r\n"))
	if want := "sup nfree/av0/av3/leak 00000000 | sup core/rx 00120034"; got != want {
		t.Fatalf("uartLines = %q, want %q", got, want)
	}
}

// A gateway that drops ICMP, or a router whose uplink is down, fails every ping while the
// radio keeps receiving: that is no reason to power-cycle the BCO. A wedged BCO receives
// nothing, and its failed pings are what count.
func TestRadioCheckJudgesTheRadioNotTheGateway(t *testing.T) {
	t.Parallel()

	var received uint64

	rxOK := true
	counter := func() (uint64, bool) { return received, rxOK }
	noPing := func() (bool, bool) { return false, true }

	icmpFiltered := radioCheck(noPing, func() (uint64, bool) {
		received += 7

		return received, true
	})
	for i := range 5 {
		if !passes(icmpFiltered) && i > 0 {
			t.Fatalf("check %d: a receiving radio behind an ICMP-dropping gateway failed", i)
		}
	}

	received = 100

	wedged := radioCheck(noPing, counter)
	for i := range 5 {
		if passes(wedged) {
			t.Fatalf("check %d: a radio that receives nothing passed", i)
		}
	}

	pingSendsARP := radioCheck(func() (bool, bool) {
		received++

		return false, true
	}, counter)
	if !passes(pingSendsARP) {
		t.Fatal("the failed ping's answered ARP is evidence of a working radio")
	}

	rxOK = false

	if !passes(radioCheck(func() (bool, bool) { return true, true }, counter)) {
		t.Fatal("a ping that answers passes without counters")
	}

	if heard, judged := radioCheck(noPing, counter)(); heard || !judged {
		t.Fatal("no counter and no ping is no evidence of a working radio")
	}
}

// passes runs one radio check and reports whether it passed.
func passes(check func() (bool, bool)) bool {
	heard, _ := check()

	return heard
}

// On the own BCO link the frames arrive on wlan0 and eth0 while bcolink0 stays at 0, also on a
// healthy ST20. A gateway that does not answer ping must not look like a wedge then: the
// count has to follow wlan0, or a working radio is power-cycled every ~12 minutes.
func TestRadioCheckCountsTheOwnLinksPortsNotBcolink0(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	setRx := func(netdev string, count uint64) {
		t.Helper()

		dir := filepath.Join(root, netdev, "statistics")

		err := os.MkdirAll(dir, 0o700)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(filepath.Join(dir, "rx_packets"), []byte(strconv.FormatUint(count, 10)+"\n"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	setRx("bcolink0", 0)
	setRx("wlan0", 100)

	noPing := func() (bool, bool) { return false, true }
	healthy := radioCheck(noPing, func() (uint64, bool) { return rxPackets(root, "wlan0", "eth0") })
	healthy() // the first check has nothing to compare with

	for i := range 5 {
		setRx("wlan0", uint64(200+i))

		if !passes(healthy) {
			t.Fatalf("check %d: a radio receiving on wlan0 failed because bcolink0 counts none", i)
		}
	}

	// What lanRxPackets used to read: no evidence however much the radio receives.
	if n, ok := rxPackets(root, "bcolink0"); !ok || n != 0 {
		t.Fatalf("bcolink0 = %d, %v; the fixture is meant to keep it at 0", n, ok)
	}

	wedged := radioCheck(noPing, func() (uint64, bool) { return rxPackets(root, "wlan0", "eth0") })
	wedged()

	for i := range 5 {
		if passes(wedged) {
			t.Fatalf("check %d: a radio that receives nothing on wlan0 or eth0 passed", i)
		}
	}

	// The wired port counts too, and a port that is missing is not an error.
	setRx("eth0", 3)

	if got, ok := rxPackets(root, "wlan0", "eth0"); !ok || got != 204+3 {
		t.Fatalf("rxPackets = %d, %v, want wlan0 + eth0", got, ok)
	}

	if _, ok := rxPackets(t.TempDir(), "wlan0", "eth0"); ok {
		t.Fatal("no counters read, yet ok")
	}
}

// A hung ip is given up after ipTimeout, so it cannot hold the LAN watch and its BCO power
// cycle: both of the watch's routes to ip, the static address and the lease check, return.
func TestLANWatchGivesUpOnAHungIP(t *testing.T) {
	dir := t.TempDir()

	err := testexec.WriteFile(filepath.Join(dir, "ip"), []byte("#!/bin/sh\nexec /bin/sleep 600\n"), 0o700)
	if err != nil {
		t.Fatal(err)
	}
	// Only the stub: no udhcpc either, so redhcp ends right after its ip call.
	t.Setenv("PATH", dir)

	for name, call := range map[string]func() error{
		"static address": func() error {
			return applyStatic("st-no-such-netdev", filepath.Join(dir, "missing"))
		},
		"lease check": func() error { return redhcp("st-no-such-netdev") },
	} {
		start := time.Now()

		err := call()

		if took := time.Since(start); took > 2*ipTimeout {
			t.Fatalf("%s: returned after %v with a hung ip, want about %v", name, took, ipTimeout)
		}

		if err == nil {
			t.Fatalf("%s: no error with a hung ip", name)
		}
	}
}

// Without a gateway there is nothing to ping: no frames then is no verdict, frames still are.
func TestRadioCheckWithoutAGatewayJudgesNothing(t *testing.T) {
	t.Parallel()

	var received uint64

	noGateway := func() (bool, bool) { return false, false }
	check := radioCheck(noGateway, func() (uint64, bool) { return received, true })

	for i := range 3 {
		if heard, judged := check(); heard || judged {
			t.Fatalf("check %d: no gateway and no frames judged (heard %v)", i, heard)
		}
	}

	received++

	if heard, judged := check(); !heard || !judged {
		t.Fatal("frames arriving without a gateway are evidence of a working radio")
	}
}

// 2026-12-23: the ST20's radio went deaf in standby, two checks failed, and the Wi-Fi manager
// dropped the lease 60 s later. With no gateway the checks judge nothing, so they neither cycle
// nor clear the count: the manager's report of a join that found no network is the third
// failure, the BCO is cycled, and the Wi-Fi manager starts over on the new netdevs.
func TestLANWatchCyclesARadioTheWiFiFindsDeaf(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var checks atomic.Int32

	reports := make(chan bool)
	cycled, restarted := make(chan struct{}, 1), make(chan struct{}, 1)
	watch := wifiWatch(reports, cycled, restarted, func() (bool, bool) {
		return false, checks.Add(1) <= 2 // two failed pings, then the lease is gone
	})

	go watch.Run(ctx)

	for checks.Load() < 10 {
		time.Sleep(time.Millisecond)
	}

	select {
	case <-cycled:
		t.Fatal("cycled on two failed checks and a lease gone")
	default:
	}

	reports <- false

	for _, step := range []chan struct{}{cycled, restarted} {
		select {
		case <-step:
		case <-time.After(5 * time.Second):
			t.Fatal("a deaf radio was not cycled, or the Wi-Fi manager not restarted after it")
		}
	}
}

// A radio that is fine with no saved network in range finds other networks, or hears probes
// on the setup AP: each such report clears the count, so the deaf reports between them never
// add up to a cycle. Three deaf ones in a row do.
func TestLANWatchCountsDeafReportsInARow(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	reports := make(chan bool)
	cycled := make(chan struct{}, 1)
	watch := wifiWatch(reports, cycled, nil, func() (bool, bool) { return false, false })

	go watch.Run(ctx)

	// Each send waits for the watch to take it, so the one after a third deaf report in a
	// row would only be taken after the cycle.
	for _, heard := range []bool{false, false, true, false, false, true, false, true} {
		reports <- heard
	}

	select {
	case <-cycled:
		t.Fatal("cycled a radio that heard between its deaf reports")
	default:
	}

	for range 3 {
		reports <- false
	}

	select {
	case <-cycled:
	case <-time.After(5 * time.Second):
		t.Fatal("three deaf reports in a row did not cycle the BCO")
	}
}

// errNoGPIO is a power cycle that fails.
var errNoGPIO = errors.New("no GPIO")

// A power cycle that fails changes nothing on the BCO: the Wi-Fi manager is not restarted, and
// the watch tries again after twice as many misses.
func TestLANWatchFailedCycleRestartsNothing(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	reports := make(chan bool)
	// Unbuffered: the watch stays in a cycle until the test has seen it, so no report slips in
	// between and is counted towards the next one.
	cycled, restarted := make(chan struct{}), make(chan struct{}, 1)
	watch := wifiWatch(reports, cycled, restarted, func() (bool, bool) { return false, false })
	watch.Cycle = func() error {
		cycled <- struct{}{}

		return errNoGPIO
	}

	go watch.Run(ctx)

	// Until the first cycle: the watch drops a report it finds waiting as it starts.
	for first := false; !first; {
		select {
		case reports <- false:
		case <-cycled:
			first = true
		}
	}

	for range 5 {
		reports <- false
	}

	select {
	case <-cycled:
		t.Fatal("tried again before twice the misses")
	case reports <- false:
	}

	select {
	case <-cycled:
	case <-time.After(5 * time.Second):
		t.Fatal("did not try again after twice the misses")
	}

	select {
	case <-restarted:
		t.Fatal("restarted the Wi-Fi manager after a cycle that failed")
	default:
	}
}

// A radio that hears nothing however often the BCO is cycled (no network in range, the router
// off) is cycled four times, at 3, 6, 12 and 24 misses, and then left alone until it hears.
func TestLANWatchStopsCyclingARadioThatNeverHears(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var cycles atomic.Int32

	reports := make(chan bool)
	watch := wifiWatch(reports, nil, nil, func() (bool, bool) { return false, false })
	watch.Cycle = func() error {
		cycles.Add(1)

		return nil
	}

	go watch.Run(ctx)

	deaf := func(n int) {
		for range n {
			reports <- false
		}
	}

	deaf(3 + 6 + 12 + 24 + 100)

	if got := cycles.Load(); got != 4 {
		t.Fatalf("cycled %d times, want 4", got)
	}

	reports <- true

	deaf(3)

	reports <- true // taken only once the third deaf report was judged

	if got := cycles.Load(); got != 5 {
		t.Fatalf("cycled %d times after the radio heard and failed 3 times again, want 5", got)
	}
}

// wifiWatch is a LAN watch whose link is always there, checking radio on every poll.
func wifiWatch(reports chan bool, cycled, restarted chan struct{}, radio func() (bool, bool)) LANWatch {
	return LANWatch{
		Link: func() string { return "wlan0" },
		Cycle: func() error {
			cycled <- struct{}{}

			return nil
		},
		Apply:      func(string) error { return nil },
		Wait:       time.Millisecond,
		Tries:      2,
		Poll:       time.Millisecond,
		UpPoll:     0,
		Log:        slog.New(slog.DiscardHandler),
		Radio:      radio,
		RadioPolls: 1,
		RadioMiss:  3,
		Evidence:   nil,
		Held:       nil,
		Reports:    reports,
		Cycled: func() {
			if restarted != nil {
				restarted <- struct{}{}
			}
		},
	}
}
