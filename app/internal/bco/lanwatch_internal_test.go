// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bco

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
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
		Radio: func() bool {
			checks++

			return false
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
	noPing := func() bool { return false }

	icmpFiltered := radioCheck(noPing, func() (uint64, bool) {
		received += 7

		return received, true
	})
	for i := range 5 {
		if !icmpFiltered() && i > 0 {
			t.Fatalf("check %d: a receiving radio behind an ICMP-dropping gateway failed", i)
		}
	}

	received = 100

	wedged := radioCheck(noPing, counter)
	for i := range 5 {
		if wedged() {
			t.Fatalf("check %d: a radio that receives nothing passed", i)
		}
	}

	pingSendsARP := radioCheck(func() bool {
		received++

		return false
	}, counter)
	if !pingSendsARP() {
		t.Fatal("the failed ping's answered ARP is evidence of a working radio")
	}

	rxOK = false

	if !radioCheck(func() bool { return true }, counter)() {
		t.Fatal("a ping that answers passes without counters")
	}

	if radioCheck(noPing, counter)() {
		t.Fatal("no counter and no ping is no evidence of a working radio")
	}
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

	noPing := func() bool { return false }
	healthy := radioCheck(noPing, func() (uint64, bool) { return rxPackets(root, "wlan0", "eth0") })
	healthy() // the first check has nothing to compare with

	for i := range 5 {
		setRx("wlan0", uint64(200+i))

		if !healthy() {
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
		if wedged() {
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
