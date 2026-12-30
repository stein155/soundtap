// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wifi

import (
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/wpactrl"
	"github.com/stein155/soundtap/app/internal/wpactrl/wpactrltest"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func countPrefix(calls []string, prefix string) int {
	count := 0

	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			count++
		}
	}

	return count
}

// The IEEE 802.11i test vector: what wpa_passphrase gives for "password" on "IEEE".
func TestPassphraseBecomesTheKeyWpaPassphraseGives(t *testing.T) {
	t.Parallel()

	decoded, err := decode(NewRecord("IEEE", "", "password"))
	if err != nil {
		t.Fatal(err)
	}

	if decoded.keyHex != "f42c6fc52df0ebef9ebb4b90b38a5f902e83fe1b135a70e23aed762e9710a12e" {
		t.Fatalf("key = %s", decoded.keyHex)
	}

	raw := strings.Repeat("Ab", 32)

	decoded, err = decode(NewRecord("home", "", raw))
	if err != nil || !strings.EqualFold(decoded.keyHex, raw) {
		t.Fatalf("raw key = %q, %v", decoded.keyHex, err)
	}

	decoded, err = decode(NewRecord("cafe", "", ""))
	if err != nil || decoded.keyHex != "" {
		t.Fatalf("open network = %q, %v", decoded.keyHex, err)
	}

	for name, rec := range map[string]Record{
		"bad base64":       {SSIDB64: "!!", PSKB64: "", HexPSK: "", Security: "", WEPKeyIndex: 0},
		"short passphrase": NewRecord("home", "", "short"),
		"bad hex": {
			SSIDB64: b64("home"), PSKB64: "", HexPSK: strings.Repeat("z", 64), Security: "", WEPKeyIndex: 0,
		},
	} {
		_, err := decode(rec)
		if err == nil {
			t.Errorf("%s decoded", name)
		}
	}
}

// A WEP network (ADR 0136) is stored with its key as typed and SECURITY=wep, the known list's
// fourth field says wep, and wpa_supplicant gets the key in hex.
func TestWEPRecord(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ key, hex string }{
		{"abcde", "6162636465"},
		{"0123456789abc", "30313233343536373839616263"},
		{"A1B2C3D4E5", "a1b2c3d4e5"},
		{strings.Repeat("Fe", 13), strings.Repeat("fe", 13)},
	} {
		rec := NewRecord("old net", SecurityWEP, test.key)
		if rec.Security != SecurityWEP || rec.HexPSK != "" {
			t.Fatalf("%q: record %+v", test.key, rec)
		}

		conf := string(ConfBytes(rec))
		if !strings.Contains(conf, "\nSECURITY=wep\n") || ParseConf([]byte(conf)) != rec {
			t.Errorf("%q: wifi.conf %q", test.key, conf)
		}

		if line := rec.Line(); !strings.HasSuffix(line, " wep") || ParseKnown([]byte(line + "\n"))[0] != rec {
			t.Errorf("%q: known line %q", test.key, line)
		}

		decoded, err := decode(rec)
		if err != nil || decoded.wepHex != test.hex || decoded.keyHex != "" {
			t.Errorf("%q: decoded %+v, %v", test.key, decoded, err)
		}
	}

	for _, bad := range []string{"", "abcd", "abcdef", "12345678901", "zz23456789", "abc\x01e"} {
		if IsWEPKey(bad) {
			t.Errorf("%q is a WEP key", bad)
		}

		_, err := decode(NewRecord("old net", SecurityWEP, bad))
		if err == nil {
			t.Errorf("%q decoded", bad)
		}
	}
	// a WPA passphrase of five characters is no network at all, as before
	_, err := decode(NewRecord("home", "", "abcde"))
	if err == nil {
		t.Error("a 5-character WPA passphrase decoded")
	}
}

func TestRawKeyJoinsWithoutSAE(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", strings.Repeat("ab", 32))
	bench.sys.where["home"] = "ok"
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })

	cmds := bench.sys.supServer().Commands()
	if !slices.Contains(cmds, "SET_NETWORK 0 key_mgmt WPA-PSK WPA-PSK-SHA256") {
		t.Errorf("a raw key's network: %q", cmds)
	}

	for _, c := range cmds {
		if strings.Contains(c, "sae") {
			t.Errorf("a raw key has no SAE: %q", c)
		}
	}
}

func TestWEPNetworkJoins(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")

	err := WriteConf(bench.conf, NewRecord("oldnet", SecurityWEP, "abcde"))
	if err != nil {
		t.Fatal(err)
	}

	bench.sys.where["oldnet"] = "ok"
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })

	cmds := bench.sys.supServer().Commands()
	for _, want := range []string{
		"SET_NETWORK 0 key_mgmt NONE", "SET_NETWORK 0 wep_key0 6162636465", "SET_NETWORK 0 wep_tx_keyidx 0",
		"SET_NETWORK 0 auth_alg OPEN SHARED",
	} {
		if !slices.Contains(cmds, want) {
			t.Errorf("wpa_supplicant never got %q: %q", want, cmds)
		}
	}

	for _, c := range cmds {
		if strings.HasPrefix(c, "SET_NETWORK 0 psk") {
			t.Errorf("a WEP network got a PSK: %q", c)
		}
	}
}

// A WEP key saved at another index (stock's BCO had key 2) is stored with it, in wifi.conf
// and in the known list, and wpa_supplicant gets the key at that index and sends with it.
func TestWEPKeyIndexJoins(t *testing.T) {
	t.Parallel()

	rec := NewRecord("oldnet", SecurityWEP, "abcde")
	rec.WEPKeyIndex = 2

	conf := string(ConfBytes(rec))
	if !strings.HasSuffix(conf, "SECURITY=wep\nWEP_KEYIDX=2\n") || ParseConf([]byte(conf)) != rec {
		t.Fatalf("wifi.conf %q reads as %+v", conf, ParseConf([]byte(conf)))
	}

	if line := rec.Line(); !strings.HasSuffix(line, " wep 2") || ParseKnown([]byte(line + "\n"))[0] != rec {
		t.Fatalf("known line %q", line)
	}

	// an index out of range, or on a network that is not WEP, reads as key 0
	for _, bad := range []string{"SECURITY=wep\nWEP_KEYIDX=4\n", "SECURITY=wep\nWEP_KEYIDX=x\n", "WEP_KEYIDX=-1\n"} {
		if got := ParseConf([]byte(bad)); got.WEPKeyIndex != 0 {
			t.Errorf("%q: index %d", bad, got.WEPKeyIndex)
		}
	}

	if got := ParseKnown([]byte("b2xk - - - 2\n")); got[0].WEPKeyIndex != 0 {
		t.Errorf("a network that is not WEP has a WEP key index: %+v", got[0])
	}

	bench := newRig(t, "rhino")

	err := WriteConf(bench.conf, rec)
	if err != nil {
		t.Fatal(err)
	}

	bench.sys.where["oldnet"] = "ok"
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })

	cmds := bench.sys.supServer().Commands()
	for _, want := range []string{"SET_NETWORK 0 wep_key2 6162636465", "SET_NETWORK 0 wep_tx_keyidx 2"} {
		if !slices.Contains(cmds, want) {
			t.Errorf("wpa_supplicant never got %q: %q", want, cmds)
		}
	}

	if slices.Contains(cmds, "SET_NETWORK 0 wep_key0 6162636465") {
		t.Errorf("the key went in at index 0: %q", cmds)
	}
}

// lockedWriter is a log sink the manager's goroutine and the test share.
type lockedWriter struct {
	w  *strings.Builder
	mu sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.w.Write(p) //nolint:wrapcheck // strings.Builder never fails
}

func (l *lockedWriter) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.w.String()
}

// A wpa_supplicant without PSK-SHA256 joins over plain WPA-PSK and says so once.
func TestJoinWithoutPSKSHA256FallsBackToWPAPSK(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.refuse = func(variable, value string) bool {
		return variable == keyMgmt && strings.Contains(value, "SHA256")
	}
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })

	if cmds := bench.sys.supServer().Commands(); !slices.Contains(cmds, "SET_NETWORK 0 key_mgmt WPA-PSK") {
		t.Fatalf("the network did not fall back to WPA-PSK: %q", cmds)
	}

	bench.stop()

	if !bench.m.refused[refusedSHA256] {
		t.Errorf("refused = %v; want PSK-SHA256", bench.m.refused)
	}
}

// A wpa_supplicant that does not start with pmf=1 starts without it.
func TestSupplicantStartsWithoutPMF(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.badConf = "pmf=1"
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })

	conf := bench.read(filepath.Join(bench.p.Tmp, "wpa_supplicant.conf"))
	if conf != "ctrl_interface="+bench.p.CtrlDir+"\n" {
		t.Fatalf("wpa_supplicant.conf = %q; want the control socket alone", conf)
	}
}

// A pid file whose pid is another program's by now (the daemon ended, its pid was reused)
// sends that process no signal, and the stale pid file goes.
func TestStoppingAStalePidFileSignalsNoOtherProcess(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	path := bench.m.pid("wpa")
	pid := bench.sys.spawn(path, "sh", nil)

	bench.m.stopDaemon(t.Context(), "wpa")

	if sig := bench.sys.Signals(); len(sig) != 0 {
		t.Errorf("signals %q reached pid %d, which is sh's", sig, pid)
	}

	if exists(path) {
		t.Error("the stale pid file stayed")
	}
}

// A Wi-Fi udhcpc pid file whose pid the wired udhcpc has by now (init.d starts it on eth0 with
// a pid file of its own) sends the wired one no signal, and the stale pid file goes.
func TestStoppingDHCPLeavesTheWiredUdhcpcAlone(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	path := bench.m.pid("udhcpc")
	pid := bench.sys.spawn("", "udhcpc", []string{"-i", "eth0", "-p", "/run/soundtap-udhcpc-eth0.pid", "-b"})
	_ = os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o644)

	bench.m.stopDaemon(t.Context(), "udhcpc")

	if sig := bench.sys.Signals(); len(sig) != 0 {
		t.Errorf("signals %q reached the wired udhcpc at pid %d", sig, pid)
	}

	if exists(path) {
		t.Error("the stale pid file stayed")
	}
}

// A daemon that could not be pinned (no pidfd: ENOSYS, EMFILE) is not signalled by its bare
// pid, and its pid file stays for the next cleanup.
func TestADaemonThatCannotBePinnedIsNotSignalled(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	path := bench.m.pid("wpa")
	pid := bench.sys.spawn(path, "wpa_supplicant", []string{"-B", "-P", path})
	bench.sys.findErr = syscall.EMFILE

	bench.m.stopDaemon(t.Context(), "wpa")

	if sig := bench.sys.Signals(); len(sig) != 0 {
		t.Errorf("signals %q reached pid %d without a pidfd", sig, pid)
	}

	if !exists(path) {
		t.Error("the pid file went with the daemon still running")
	}
}

// A daemon whose signal fails for another reason than its end (EPERM) may still run, so its
// pid file stays for the next cleanup.
func TestADaemonThatCouldNotBeSignalledKeepsItsPidFile(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	path := bench.m.pid("wpa")
	bench.sys.spawn(path, "wpa_supplicant", []string{"-B", "-P", path})
	bench.sys.signalErr = syscall.EPERM

	bench.m.stopDaemon(t.Context(), "wpa")

	if !exists(path) {
		t.Error("the pid file went with the daemon still running")
	}
}

// A pid reused while the stopped daemon is waited for gets no SIGKILL: the signals go to the
// process found at the start, not to its pid.
func TestAPidReusedAfterSIGTERMIsNotKilled(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	pid := bench.sys.spawn(bench.m.pid("wpa"), "wpa_supplicant", []string{"-B", "-P", bench.m.pid("wpa")})
	bench.sys.onTerm = func(p int) { bench.sys.reuse(p, "sh") }

	bench.m.stopDaemon(t.Context(), "wpa")

	if slices.Contains(bench.sys.Signals(), fmt.Sprintf("%d %s", pid, syscall.SIGKILL)) {
		t.Errorf("pid %d, sh's by then, got SIGKILL: signals %q", pid, bench.sys.Signals())
	}

	if bench.sys.Signal(pid, 0) != nil {
		t.Errorf("sh at pid %d did not survive", pid)
	}
}

// A daemon stopped while the transition is cancelled does not hold the cancel up for
// Timing.Gone, gets no SIGKILL, and keeps its pid file for the next cleanup.
func TestStoppingADaemonEndsWithTheTransition(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.m.cfg.Timing.Gone = 5 * time.Second
	path := bench.m.pid("wpa")
	pid := bench.sys.spawn(path, "wpa_supplicant", []string{"-B", "-P", path})
	bench.sys.onTerm = func(p int) { // it outlives SIGTERM
		bench.sys.mu.Lock()
		bench.sys.alive[p] = true
		bench.sys.mu.Unlock()
	}

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)

	start := time.Now()

	bench.m.stopDaemon(ctx, "wpa")

	if took := time.Since(start); took > time.Second {
		t.Errorf("stopping took %v after the cancel", took)
	}

	if slices.Contains(bench.sys.Signals(), fmt.Sprintf("%d %s", pid, syscall.SIGKILL)) {
		t.Errorf("pid %d got SIGKILL after the cancel", pid)
	}

	if !exists(path) {
		t.Error("the pid file went with the daemon still running")
	}
}

// A lingering wpa_supplicant that takes a while to end after SIGKILL (the kernel tears it down
// after the signal) is waited for, so starting over still joins without the setup AP.
func TestStartingOverWaitsForAKilledSupplicantToEnd(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.m.cfg.Timing.Gone = 300 * time.Millisecond
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.killDelay = 100 * time.Millisecond
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	bench.sys.mu.Lock()
	bench.sys.lingers = true
	sup := bench.sys.sup
	bench.sys.mu.Unlock()

	sup.mu.Lock()
	sup.stuck, sup.connected, sup.state = true, false, "SCANNING"
	sup.mu.Unlock()

	bench.eventually("the join after starting over", func() bool { return bench.joinCount() == 2 })

	if n := countPrefix(bench.sys.Calls(), "wpa_supplicant"); n != 2 {
		t.Errorf("wpa_supplicant started %d times, want 2 (once, and once after the kill)", n)
	}

	if n := countPrefix(bench.sys.Calls(), "hostapd"); n != 0 {
		t.Errorf("the setup AP opened %d times with the saved network in range", n)
	}
}

// A wpa_supplicant start that fails for a reason of the moment (the interface not up yet)
// joins without pmf that once, but the next start offers them again: only
// a refusal that names them is kept.
func TestSupplicantKeepsPMFAfterAPassingFailure(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.busy = 1
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })
	bench.stop()

	if bench.m.refused[refusedGlobal] {
		t.Fatalf("a busy interface was taken for a refused pmf=1: refused = %v", bench.m.refused)
	}

	err := bench.m.startSupplicant(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	conf := bench.read(filepath.Join(bench.p.Tmp, "wpa_supplicant.conf"))
	if conf != supplicantConf(bench.p.CtrlDir) {
		t.Fatalf("wpa_supplicant.conf = %q; want pmf=1 again", conf)
	}
}

// A saved network heard only as WPA3 (SAE without PSK) is wpa3_required; one with a PSK side, as
// a WPA2/WPA3 router has, is not.
func TestWPA3OnlyNetworkIsWPA3Required(t *testing.T) {
	t.Parallel()

	for flags, want := range map[string]bool{"[RSN-SAE-CCMP][ESS]": true, "[RSN-PSK+SAE-CCMP][ESS]": false} {
		srv := wpactrltest.Listen(t, wpactrltest.ShortDir(t), "wlan9", func(cmd string) string {
			if cmd == "SCAN_RESULTS" {
				row := "aa:bb:cc:dd:ee:01\t2437\t-50\t" + flags + "\thome\n"

				return "bssid / frequency / signal level / flags / ssid\n" + row
			}

			return "OK\n"
		})

		conn, err := wpactrl.Dial(srv.Path, filepath.Dir(srv.Path))
		if err != nil {
			t.Fatal(err)
		}

		saved, err := decode(NewRecord("home", "", "homepass1"))
		if err != nil {
			t.Fatal(err)
		}

		sess := &session{conn: conn, records: map[int]Record{}, wrongKey: false, security: false, lost: false}
		if got := wpa3Only(context.Background(), sess, &saved); got != want {
			t.Errorf("%s: wpa3Only = %v, want %v", flags, got, want)
		}

		conn.Close()
	}
}

// A WEP network on a build without CONFIG_WEP is skipped and the next saved network joins.
func TestWEPWithoutSupportJoinsTheNextNetwork(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")

	err := WriteConf(bench.conf, NewRecord("oldnet", SecurityWEP, "abcde"))
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(bench.conf+".known", []byte(NewRecord("home", "", "homepass1").Line()+"\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	bench.sys.where["oldnet"] = "ok"
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.refuse = func(variable, _ string) bool { return variable == "wep_key0" }
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })

	cmds := bench.sys.supServer().Commands()
	if !slices.Contains(cmds, "REMOVE_NETWORK 0") || slices.Contains(cmds, "ENABLE_NETWORK 0") ||
		!slices.Contains(cmds, "ENABLE_NETWORK 1") {
		t.Fatalf("the WEP network was not skipped for the next one: %q", cmds)
	}
}

// A join adds its line to the boot trace on flash, which init trims only at boot: a trace
// already at the cap gets no more, so a network that keeps dropping cannot fill the flash.
func TestJoinLeavesAFullBootTraceAlone(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	full := strings.Repeat("x", bootTraceMax-1) + "\n"

	err := os.WriteFile(bench.p.BootLog, []byte(full), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the join's bookkeeping", func() bool { return bench.joinCount() == 1 })

	if got := bench.read(bench.p.BootLog); got != full {
		t.Errorf("a full boot trace is now %d bytes, want %d", len(got), len(full))
	}
}

func TestJoinSavedNetwork(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("network-ready", func() bool { return bench.exists("network-ready") })
	bench.eventually("the join's bookkeeping", func() bool { return bench.joinCount() == 1 })

	conf := bench.read(filepath.Join(bench.p.Tmp, "wpa_supplicant.conf"))
	if conf != "ctrl_interface="+bench.p.CtrlDir+"\npmf=1\n" {
		t.Fatalf("wpa_supplicant.conf = %q; want the control socket and PMF where possible, no key", conf)
	}

	cmds := bench.sys.supServer().Commands()
	for _, want := range []string{
		"ATTACH", "SET_NETWORK 0 ssid 686f6d65", "SET_NETWORK 0 scan_ssid 1",
		"SET_NETWORK 0 priority 6", "ENABLE_NETWORK 0",
	} {
		if !slices.Contains(cmds, want) {
			t.Errorf("wpa_supplicant never got %q: %q", want, cmds)
		}
	}

	for _, c := range cmds {
		if strings.Contains(c, "homepass1") {
			t.Errorf("the passphrase reached wpa_supplicant in the clear: %q", c)
		}
	}
	// every PSK network type (ADR 0136): WPA/WPA2 and PSK-SHA256, no SAE; management
	// frame protection is the global pmf=1 above
	if !slices.Contains(cmds, "SET_NETWORK 0 key_mgmt WPA-PSK WPA-PSK-SHA256") {
		t.Errorf("wpa_supplicant never got WPA-PSK WPA-PSK-SHA256: %q", cmds)
	}

	for _, c := range append(cmds, conf) {
		if strings.Contains(c, "SAE") || strings.Contains(c, "sae") {
			t.Errorf("WPA3 offered: %q", c)
		}
	}

	udhcpc := "udhcpc -i wlan0 -p " + filepath.Join(bench.p.Pid, "soundtap-udhcpc.pid") +
		" -b -A 3 -O ntpsrv -x hostname:soundtap-test"
	if !bench.sys.called(udhcpc) {
		t.Errorf("udhcpc not started as before: %q", bench.sys.Calls())
	}

	if !bench.sys.called("iw dev wlan0 set power_save off") || !bench.sys.called("iw reg set 00") {
		t.Errorf("station setup missing: %q", bench.sys.Calls())
	}
	// power save goes off again, and is read back, once the station has associated: not only
	// before wpa_supplicant starts (a WiLink in power save answers mDNS only at its DTIM wake)
	calls := bench.sys.Calls()
	started := slices.IndexFunc(calls, func(c string) bool { return strings.HasPrefix(c, "wpa_supplicant ") })
	after := 0

	for _, c := range calls[started+1:] {
		if c == "iw dev wlan0 set power_save off" {
			after++
		}
	}

	if started < 0 || after == 0 || !bench.sys.called("iw dev wlan0 get power_save") {
		t.Errorf("power save not set off and read back after the association: %q", calls)
	}

	if bench.read(bench.conf+".good") != bench.read(bench.conf) {
		t.Error("wifi.conf.good is not the network that joined")
	}

	if got := bench.read(bench.conf + ".known"); got != NewRecord("home", "", "homepass1").Line()+"\n" {
		t.Errorf("known = %q", got)
	}

	if !strings.Contains(bench.read(bench.p.BootLog), " wifi: associated after ") {
		t.Errorf("boot log = %q", bench.read(bench.p.BootLog))
	}

	if bench.exists("wifi-join-failed") || bench.exists("setup-ap") || bench.sys.called("hostapd") {
		t.Error("a join that worked left setup state behind")
	}

	if bench.lastProblem() != "" {
		t.Errorf("problem = %q", bench.lastProblem())
	}
}

func TestWrongPasswordFallsBackToTheLastNetworkThatWorked(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")

	err := WriteConf(bench.conf+".good", NewRecord("home", "", "homepass1"))
	if err != nil {
		t.Fatal(err)
	}

	bench.save("home", "typo-pass")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the join after the fallback", func() bool { return bench.joinCount() == 1 })

	if bench.read(bench.conf) != string(ConfBytes(NewRecord("home", "", "homepass1"))) {
		t.Fatalf("wifi.conf = %q; want the last good one back", bench.read(bench.conf))
	}

	got := strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-fallback-reason")))
	if got != "wrong_password" {
		t.Fatalf("fallback reason = %q", got)
	}

	if bench.exists("wifi-join-failed") || bench.sys.called("hostapd") {
		t.Fatal("the fallback opened the setup AP or kept the failure")
	}

	if n := countPrefix(bench.sys.Calls(), "wpa_supplicant "); n != 2 {
		t.Fatalf("wpa_supplicant ran %d times; want the failed join and the fallback", n)
	}
}

// The same network retyped with a wrong password on an ST20: its BCO runs the handshake, so
// wpa_supplicant stays in ASSOCIATING and hears of the wrong key only as status 15. That still
// reads as a wrong password, and the last profile of the network that worked comes back.
func TestBCOWrongPasswordOnTheSameNetworkFallsBack(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "spotty")
	good := NewRecord("home", "", "homepass1")

	err := WriteConf(bench.conf+".good", good)
	if err != nil {
		t.Fatal(err)
	}

	bench.save("home", "homepass2")
	bench.sys.where["home"] = "ok_bco"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the join after the fallback", func() bool { return bench.joinCount() == 1 })

	if bench.read(bench.conf) != string(ConfBytes(good)) {
		t.Fatalf("wifi.conf = %q; want the last good one back", bench.read(bench.conf))
	}

	got := strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-fallback-reason")))
	if got != "wrong_password" {
		t.Fatalf("fallback reason = %q", got)
	}

	if bench.sys.called("hostapd") {
		t.Fatal("the fallback opened the setup AP")
	}
}

func TestWrongPasswordWithoutALastGoodOpensTheSetupAP(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "typo-pass")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.iwScan = "BSS 00:11(on wlan0)\n\tfreq: 2437\nBSS 00:12(on wlan0)\n\tfreq: 2412.0\n"

	bench.sys.env = "country_code=NL\n"

	mtd := "dev:    size   erasesize  name\nmtd5: 00020000 00020000 \"NAND.U-Boot-Env\"\n"

	err := os.WriteFile(bench.p.ProcMTD, []byte(mtd), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	bench.start()

	// The idle AP gives way to the retry after Timing.LongPause, which clears its state:
	// read it while the AP is still up, however long a loaded runner takes to look.
	var joinFailed, scan string

	bench.eventually("the setup AP", func() bool {
		if !bench.exists("setup-ap") || !bench.exists("network-ready") {
			return false
		}

		joinFailed = strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-join-failed")))
		scan = bench.read(bench.p.ScanCache)

		return bench.exists("network-ready")
	})

	if joinFailed != "wrong_password" {
		t.Fatalf("join failed = %q", joinFailed)
	}

	hostapd := bench.read(filepath.Join(bench.p.Tmp, "hostapd.conf"))

	want := "interface=wlan1\ndriver=nl80211\nssid=SoundTap ST10 C3D411\nhw_mode=g\nchannel=11\nwmm_enabled=0\n" +
		"country_code=NL\nieee80211d=1\n"
	if hostapd != want {
		t.Fatalf("hostapd.conf = %q", hostapd)
	}

	if got := bench.read(filepath.Join(bench.p.IPv6Conf, "wlan1", "accept_ra")); got != "0\n" {
		t.Fatalf("wlan1 accept_ra = %q, want router advertisements refused", got)
	}

	for _, c := range []string{
		"iw phy phy0 interface add wlan1 type __ap", "ip addr add 192.168.42.1/24 dev wlan1",
		"lan-allow add wlan1 192.168.42.1 24", "dnsd -i 192.168.42.1", "udhcpd -f -v",
	} {
		if !bench.sys.called(c) {
			t.Errorf("setup AP step %q missing", c)
		}
	}

	if !strings.Contains(bench.read(filepath.Join(bench.p.Tmp, "udhcpd.conf")), "option lease 600") {
		t.Error("udhcpd lease is not 600 s")
	}

	if scan != bench.sys.iwScan {
		t.Error("the setup page's scan is not cached")
	}
	// Idle AP: after the long pause the saved network is tried again.
	bench.eventually("the retry", func() bool { return countPrefix(bench.sys.Calls(), "wpa_supplicant ") >= 2 })
}

// A password mistyped while setting up a new speaker opens the AP for setup again: nothing has
// joined since the setup AP, so the phone corrects it without the hold. Once a join works, the
// AP after a later failure only waits for the retry, and a Wi-Fi change from it keeps the hold.
func TestTheSetupAPStaysForSetupUntilAJoinWorks(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()

	marker := func() string { return bench.read(filepath.Join(bench.p.State, "setup-ap")) }
	failed := func() string {
		return strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-join-failed")))
	}

	// Up and handing out leases, as before a phone can save anything on it.
	bench.eventually("the setup AP", func() bool {
		return marker() == SetupAPForSetup && bench.exists("network-ready")
	})
	bench.save("home", "typo-pass")
	bench.m.Restart()
	// That AP gives way to the next try after Timing.LongPause: read it while it is up,
	// however long a loaded runner takes to look.
	got := ""

	bench.eventually("the AP after the typo", func() bool {
		if failed() != "wrong_password" || !bench.exists("setup-ap") {
			return false
		}

		got = marker()

		return bench.exists("setup-ap")
	})

	if got != SetupAPForSetup {
		t.Fatalf("setup AP marker = %q after a typo while setting up, want %q", got, SetupAPForSetup)
	}

	bench.save("home", "homepass1")
	bench.m.Restart()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })
	bench.sys.setAir("home", "", "", "")
	bench.m.Restart()

	// Read while that AP is up: the retry comes after Timing.ShortPause and clears it.
	got = SetupAPForSetup

	bench.eventually("the AP after the network went", func() bool {
		if failed() != "not_found" || !bench.exists("setup-ap") {
			return false
		}

		got = marker()

		return bench.exists("setup-ap")
	})

	if got != "" {
		t.Fatalf("setup AP marker = %q after a join worked, want it empty", got)
	}
}

func TestNetworkNotThereIsTriedSooner(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")

	if got := bench.m.retryPause("not_found"); got != bench.m.cfg.Timing.ShortPause {
		t.Fatalf("not_found pause = %s", got)
	}

	bench.m.tries = 10
	if got := bench.m.retryPause("not_found"); got != bench.m.cfg.Timing.LongPause {
		t.Fatalf("tenth retry pause = %s", got)
	}

	bench.m.tries = 0
	if got := bench.m.retryPause("wrong_password"); got != bench.m.cfg.Timing.LongPause {
		t.Fatalf("wrong_password pause = %s", got)
	}

	bench.start()

	// The markers are read while the AP is up: the retry after Timing.ShortPause removes them.
	marker, markedUp := "-", false

	bench.eventually("the setup AP", func() bool {
		if !bench.exists("setup-ap") {
			return false
		}

		marker = bench.read(filepath.Join(bench.p.State, "setup-ap"))
		markedUp = bench.exists(setupAPUp)

		return bench.exists("setup-ap")
	})

	if got := strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-join-failed"))); got != "not_found" {
		t.Fatalf("join failed = %q", got)
	}
	// It opened by itself, with nobody at the speaker: a Wi-Fi change from it keeps the hold.
	if marker != "" {
		t.Fatalf("setup AP marker = %q, want it empty: it only waits for the retry", marker)
	}
	// A radio that counts nothing proves nothing: the AP is up for the panel as hostapd is.
	if !markedUp {
		t.Fatal("the setup AP of a radio without the BCO's counters is not marked up")
	}
	// The router comes back: the next try joins and takes the AP down.
	bench.sys.mu.Lock()
	bench.sys.where["home"] = "ok"
	bench.sys.mu.Unlock()
	bench.eventually("the join on a retry", func() bool { return bench.joinCount() == 1 })

	if bench.exists("setup-ap") || bench.exists(setupAPUp) || bench.exists("wifi-join-failed") {
		t.Fatal("the setup AP's state stayed after the join")
	}

	bench.stop()

	if bench.m.tries != 0 {
		t.Fatalf("tries = %d after a join", bench.m.tries)
	}
}

// 2026-12-23: the ST20's radio went deaf and its join scanned nothing for 90 s, where the same
// room showed 12 networks before. A join whose scan finds no network at all reports a deaf
// radio; one that finds others, but not the saved one, a radio that hears.
func TestJoinReportsWhatTheRadioHears(t *testing.T) {
	t.Parallel()

	for _, tcase := range []struct {
		name string
		scan []string
		want bool
	}{
		{"no network at all", nil, false},
		{"only the neighbours", []string{"cafe"}, true},
	} {
		t.Run(tcase.name, func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "rhino")
			bench.save("home", "homepass1")
			bench.sys.scan = tcase.scan
			bench.start()
			bench.eventually("a verdict", func() bool { return len(bench.verdicts()) > 0 })

			if got := bench.verdicts()[0]; got != tcase.want {
				t.Fatalf("reported heard=%v, want %v", got, tcase.want)
			}
		})
	}
}

func TestJoinFailureReasons(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.scan = []string{"home"}
	bench.start()
	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })

	if got := strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-join-failed"))); got != "timeout" {
		t.Fatalf("a network in the scan that never answered = %q", got)
	}

	sess := &session{conn: nil, records: nil, wrongKey: false, security: false, lost: false}
	for seen, want := range map[string]string{
		"SCANNING ASSOCIATING 4WAY_HANDSHAKE COMPLETED":    "no_address",
		"SCANNING ASSOCIATING 4WAY_HANDSHAKE DISCONNECTED": "wrong_password",
		"SCANNING ASSOCIATING DISCONNECTED":                "refused",
	} {
		if got := joinFailure(context.Background(), sess, strings.Fields(seen), "home"); got != want {
			t.Errorf("%s: %s, want %s", seen, got, want)
		}
	}

	sess.wrongKey = true

	got := joinFailure(context.Background(), sess, []string{"SCANNING", "ASSOCIATING"}, "home")
	if got != "wrong_password" {
		t.Errorf("a WRONG_KEY event read as %s", got)
	}

	// the ST20's BCO reports its own failures as association rejects
	for code, want := range map[string]string{"15": "wrong_password", "43": "refused", "72": "refused"} {
		rejected := &session{conn: nil, records: nil, wrongKey: false, security: false, lost: false}
		bench.m.event(context.Background(), rejected, wpactrl.Event{
			Level: 3, Name: "CTRL-EVENT-ASSOC-REJECT",
			Text: "CTRL-EVENT-ASSOC-REJECT bssid=02:00:00:00:00:01 status_code=" + code,
		})

		got := joinFailure(context.Background(), rejected, []string{"SCANNING"}, "home")
		if got != want {
			t.Errorf("assoc reject status %s read as %s, want %s", code, got, want)
		}
	}
}

func TestNoWifiConfOpensTheSetupAPForGood(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.start()
	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") && bench.exists("network-ready") })

	bench.eventually("the marker that it is up for setup", func() bool {
		return bench.read(filepath.Join(bench.p.State, "setup-ap")) == SetupAPForSetup
	})

	time.Sleep(3 * bench.m.cfg.Timing.LongPause)

	if bench.sys.called("wpa_supplicant") {
		t.Fatal("nothing saved, yet a join was tried")
	}

	if !strings.Contains(bench.read(filepath.Join(bench.p.Tmp, "hostapd.conf")), "channel=6\n") {
		t.Fatal("no scan: not channel 6")
	}
}

func TestTheSetupAPKeepsTheLinkLocalAddress(t *testing.T) {
	t.Parallel()

	// A plain flush also takes the fe80 address, which Linux brings back only on an interface
	// down and up; without it avahi announces no AAAA record and a Mac waits 5 s per lookup.
	bench := newRig(t, "rhino")
	bench.start()
	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") && bench.exists("network-ready") })

	flushes := 0

	for _, call := range bench.sys.Calls() {
		if !strings.HasPrefix(call, "ip addr flush") {
			continue
		}

		flushes++

		if !strings.HasSuffix(call, " scope global") {
			t.Errorf("flush takes the link-local address too: %q", call)
		}
	}

	if flushes == 0 {
		t.Fatalf("no address flush; calls = %q", bench.sys.Calls())
	}
}

func TestSetupHoldIsBounded(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	touch(filepath.Join(bench.p.State, "setup-ap"))

	ctx := context.Background()
	if !bench.m.holdAP(ctx, 10*time.Millisecond) || countPrefix(bench.sys.Calls(), "iw dev wlan1 station dump") != 1 {
		t.Fatalf("an idle AP did not retry at once: %q", bench.sys.Calls())
	}

	bench.sys.station = "Station 12:34:56:78:9a:bc (on wlan1)\n"

	bench.m.cfg.Timing.Hold = 50 * time.Millisecond
	if !bench.m.holdAP(ctx, 10*time.Millisecond) {
		t.Fatal("a parked device held the AP for good")
	}

	if n := countPrefix(bench.sys.Calls(), "iw dev wlan1 station dump"); n != 1+5 {
		t.Fatalf("station looks = %d; want five pauses up to the hold", n)
	}

	remove(filepath.Join(bench.p.State, "setup-ap"))

	if bench.m.holdAP(ctx, time.Millisecond) {
		t.Fatal("retried with the AP gone")
	}

	if bench.m.tries != 2 {
		t.Fatalf("tries = %d", bench.m.tries)
	}
}

func TestOpenSetupKeepsTheSavedNetworkAndGoesBack(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })
	before := bench.read(bench.conf)
	bench.m.OpenSetup()
	// Someone asked for it: it is up for setup. Read while it is up, before the idle pause.
	bench.eventually("the setup AP, up for setup", func() bool {
		return bench.read(filepath.Join(bench.p.State, "setup-ap")) == SetupAPForSetup
	})

	if bench.read(bench.conf) != before {
		t.Fatal("asking for the setup AP changed wifi.conf")
	}

	bench.eventually("the way back after the idle pause", func() bool { return bench.joinCount() == 2 })
}

// A setup AP someone asked for and left unused leaves nothing behind, whether it goes idle or
// is closed (the chord again, a Wi-Fi restart): when the saved network is gone afterwards, the
// AP that opens by itself keeps the hold (ADR 0144).
func TestAnUnusedSetupAPLeavesTheOutageAPHeld(t *testing.T) {
	t.Parallel()

	for _, closed := range []bool{false, true} {
		t.Run(map[bool]string{false: "idle", true: "closed"}[closed], func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "rhino")
			bench.save("home", "homepass1")
			bench.sys.where["home"] = "ok"
			bench.start()
			bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

			marker := func() string { return bench.read(filepath.Join(bench.p.State, "setup-ap")) }
			failed := func() string {
				return strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-join-failed")))
			}

			bench.m.OpenSetup()
			bench.eventually("the setup AP, up for setup", func() bool {
				return marker() == SetupAPForSetup && bench.exists("network-ready")
			})
			bench.sys.setAir("home", "", "", "")

			if closed {
				bench.m.Restart()
			}

			got := SetupAPForSetup

			bench.eventually("the AP after the network went", func() bool {
				if failed() != "not_found" || !bench.exists("setup-ap") {
					return false
				}

				got = marker()

				return bench.exists("setup-ap")
			})

			if got != "" {
				t.Fatalf("setup AP marker = %q after the asked-for AP went unused, want it empty", got)
			}
		})
	}
}

func TestNewCredentialsJoinAndAreRemembered(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.where["office"] = "ok"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })
	bench.save("office", "officepass")
	bench.m.Restart()
	bench.eventually("the second join", func() bool { return bench.joinCount() == 2 })

	known := ParseKnown([]byte(bench.read(bench.conf + ".known")))
	if len(known) != 2 || known[0].SSIDB64 != b64("office") || known[1].SSIDB64 != b64("home") {
		t.Fatalf("known = %+v", known)
	}

	// New settings go to wpa_supplicant alone; the known networks follow once they joined,
	// below them.
	bench.eventually("home loaded after the join", func() bool {
		return slices.Contains(bench.sys.supServer().Commands(), "ENABLE_NETWORK 1")
	})

	cmds := bench.sys.supServer().Commands()
	office := slices.Index(cmds, "SET_NETWORK 0 ssid "+fmt.Sprintf("%x", "office"))
	joined := slices.Index(cmds, "ENABLE_NETWORK 0")
	home := slices.Index(cmds, "SET_NETWORK 1 ssid "+fmt.Sprintf("%x", "home"))

	if office < 0 || joined < office || home < joined || !slices.Contains(cmds, "SET_NETWORK 1 priority 5") {
		t.Fatalf("networks = %q", cmds)
	}
}

// A network forgotten while a join loads the other saved networks (addTheRest) stays out of
// wpa_supplicant: on the ST10 a forget 1 s after the lease left it loaded, and the speaker went
// back to it when its network went away.
func TestAForgetDuringTheJoinStaysForgotten(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.where["office"] = "ok"

	// What the API's forget does (cmd/soundtapd): the files, then the network if loaded.
	forgot := make(chan struct{})
	forget := func() {
		defer close(forgot)

		bench.m.EditSaved(func() {
			var keep strings.Builder

			for _, rec := range ParseKnown([]byte(bench.read(bench.conf + ".known"))) {
				if rec.SSIDB64 != b64("home") {
					keep.WriteString(rec.Line() + "\n")
				}
			}

			err := os.WriteFile(bench.conf+".known", []byte(keep.String()), 0o600)
			if err != nil {
				t.Error(err)
			}

			bench.sys.mu.Lock()
			sup := bench.sys.sup
			bench.sys.mu.Unlock()
			sup.mu.Lock()
			maps.DeleteFunc(sup.nets, func(_ int, n *fakeNet) bool { return n.ssid == "home" })
			sup.mu.Unlock()
		})
	}

	// The forget comes after the office join's addTheRest read the saved networks and before
	// it loads them; it gets a moment to finish there unless it waits for the load. Set before
	// the manager runs; the hook clears itself once it ran. The first call is the home
	// join's, which the joined count does not wait for.
	firstRead := make(chan struct{})
	bench.m.afterSavedRead = func() {
		select {
		case <-firstRead:
		default:
			close(firstRead)

			return
		}

		bench.m.afterSavedRead = nil

		go forget()

		select {
		case <-forgot:
		case <-time.After(200 * time.Millisecond):
		}
	}

	bench.start()
	<-firstRead
	bench.save("office", "officepass")
	bench.m.Restart()
	bench.eventually("home loaded after the join", func() bool {
		srv := bench.sys.supServer() // nil while the restart has a new supplicant not yet up

		return srv != nil && slices.Contains(srv.Commands(), "ENABLE_NETWORK 1")
	})
	<-forgot

	bench.sys.mu.Lock()
	sup := bench.sys.sup
	bench.sys.mu.Unlock()
	sup.mu.Lock()
	defer sup.mu.Unlock()

	for id, n := range sup.nets {
		if n.ssid == "home" {
			t.Fatalf("network %d (home) is still loaded after it was forgotten", id)
		}
	}
}

// A new network that a scan finds only late (a hidden one, which answers only a probe that
// names it) is still what joins, though the last network that worked is in range and found
// at once: the new settings are tried alone, and wifi.conf keeps them.
func TestANewNetworkIsTriedBeforeTheKnownOnes(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	home := NewRecord("home", "", "homepass1")

	err := WriteConf(bench.conf+".good", home)
	if err == nil {
		err = Remember(bench.conf+".known", home)
	}

	if err != nil {
		t.Fatal(err)
	}

	bench.save("hidden", "hiddenpass")
	bench.sys.where["home"] = "ok"
	bench.sys.where["hidden"] = "slow"
	// The join window is wall-clock time, and a loaded runner took longer than the rig's
	// 300 ms for the polls before the hidden network is found: home then joined instead.
	bench.m.cfg.Timing.Join = time.Minute
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	if got := ParseConf([]byte(bench.read(bench.conf))); got.SSIDB64 != b64("hidden") {
		t.Fatalf("wifi.conf = %+v; want the new network", got)
	}
	// Once joined, the known network is loaded below it, so losing the new one later falls
	// back to home instead of leaving the station with nothing to join.
	bench.eventually("home loaded after the join", func() bool {
		return slices.Contains(bench.sys.supServer().Commands(), "ENABLE_NETWORK 1")
	})
}

func TestAKnownNetworkInRangeBecomesWifiConf(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")

	known := ""

	var knownSb302 strings.Builder
	for i := range 6 {
		knownSb302.WriteString(NewRecord(fmt.Sprintf("n%d", i), "", "password").Line() + "\n")
	}

	known += knownSb302.String()

	err := os.WriteFile(bench.conf+".known", []byte(known), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	bench.sys.where["n2"] = "ok"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	if got := ParseConf([]byte(bench.read(bench.conf))); got.SSIDB64 != b64("n2") {
		t.Fatalf("wifi.conf = %+v", got)
	}

	got := ParseKnown([]byte(bench.read(bench.conf + ".known")))

	names := make([]string, 0, len(got))

	for _, k := range got {
		raw, _ := base64.StdEncoding.DecodeString(k.SSIDB64)
		names = append(names, string(raw))
	}

	if strings.Join(names, " ") != "n2 n0 n1 n3 n4" {
		t.Fatalf("known = %v; want the joined one first and five kept", names)
	}
	// wifi.conf and five known networks reach wpa_supplicant, the sixth does not.
	if n := countPrefix(bench.sys.supServer().Commands(), "ADD_NETWORK"); n != 6 {
		t.Fatalf("networks offered = %d", n)
	}
}

func TestReleaseZeroOneZeroFilesStillJoin(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")

	for _, name := range []string{"wifi.conf", "wifi.conf.good", "wifi.conf.known"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "nv-0.1.0", name))
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(filepath.Join(filepath.Dir(bench.conf), name), b, 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	conf, _ := os.ReadFile(bench.conf)

	nets, err := networks(bench.conf, ParseConf(conf))
	if err != nil {
		t.Fatal(err)
	}

	got := make([]string, 0, len(nets))
	for _, n := range nets {
		got = append(got, fmt.Sprintf("%s/%v", n.ssid, n.keyHex != ""))
		// a file from before ADR 0136 has no SECURITY: nothing in it is WEP
		if n.rec.Security != "" || n.wepHex != "" || n.wepIndex != 0 {
			t.Errorf("%s reads as WEP: %+v", n.ssid, n.rec)
		}
	}

	if strings.Join(got, " ") != "home/true work/true cafe/false" {
		t.Fatalf("networks = %v", got)
	}

	good, _ := os.ReadFile(bench.conf + ".good")

	decoded, err := decode(ParseConf(good))
	if err != nil || decoded.ssid != "home" {
		t.Fatalf("wifi.conf.good = %+v, %v", decoded, err)
	}
}

func TestAnotherNetworkGetsANewAddress(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")

	known := NewRecord("test-ap", "", "password").Line() + "\n"

	err := os.WriteFile(bench.conf+".known", []byte(known), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	bench.sys.where["home"] = "ok"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })
	dhcp := readPid(filepath.Join(bench.p.Pid, "soundtap-udhcpc.pid"))
	usr1 := fmt.Sprintf("%d %s", dhcp, syscall.SIGUSR1)
	usr2 := fmt.Sprintf("%d %s", dhcp, syscall.SIGUSR2)

	bench.eventually("the first renew", func() bool { return slices.Contains(bench.sys.Signals(), usr1) })

	if slices.Contains(bench.sys.Signals(), usr2) {
		t.Fatal("the first connection released the lease")
	}
	// The same network again (a router back after a power cut): renew only.
	bench.sys.supServer().Event("CTRL-EVENT-CONNECTED - Connection to aa:bb:cc:dd:ee:ff completed [id=0 id_str=]")
	bench.eventually("the second renew", func() bool { return countPrefix(bench.sys.Signals(), usr1) == 2 })

	if slices.Contains(bench.sys.Signals(), usr2) {
		t.Fatal("the same network released the lease")
	}
	// wpa_supplicant moves to the other saved network by itself.
	bench.sys.sup.mu.Lock()
	bench.sys.sup.current = 1
	bench.sys.sup.mu.Unlock()
	bench.sys.supServer().Event("CTRL-EVENT-CONNECTED - Connection to aa:bb:cc:dd:ee:01 completed [id=1 id_str=]")
	bench.eventually("release and renew", func() bool { return countPrefix(bench.sys.Signals(), usr1) == 3 })

	sig := bench.sys.Signals()
	if i := slices.Index(sig, usr2); i < 0 || i > slices.Index(sig[i:], usr1)+i {
		t.Fatalf("signals = %q; want a release before the renew", sig)
	}
}

func TestARestartedDaemonKeepsTheNetwork(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })
	bench.stop()
	wpa := readPid(filepath.Join(bench.p.Pid, "soundtap-wpa.pid"))

	next := New(bench.m.cfg)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() { defer close(done); next.Run(ctx) }()

	bench.eventually("the new daemon attached", func() bool {
		return bench.sys.supServer().Attached() >= 1 && countPrefix(bench.sys.supServer().Commands(), "STATUS") > 0
	})
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	if n := countPrefix(bench.sys.Calls(), "wpa_supplicant "); n != 1 {
		t.Fatalf("wpa_supplicant ran %d times; want it kept", n)
	}

	for _, s := range bench.sys.Signals() {
		if strings.HasPrefix(s, fmt.Sprintf("%d ", wpa)) {
			t.Fatalf("the running wpa_supplicant got %s", s)
		}
	}
}

// A Wi-Fi restart after a restarted soundtapd kept the station closes the kept control
// session. Left open, each one held a socket, its reader and a client socket file in
// /run/soundtap until soundtapd ended.
func TestARestartAfterAKeptStationClosesItsSession(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })
	bench.stop()

	problems := func() int {
		bench.mu.Lock()
		defer bench.mu.Unlock()

		return len(bench.problems)
	}
	problemsBefore := problems()
	next := New(bench.m.cfg)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() { defer close(done); next.Run(ctx) }()

	defer func() { cancel(); <-done }()

	// The new daemon clears the problem once it has found the station joined and kept it.
	bench.eventually("the new daemon kept the station", func() bool { return problems() > problemsBefore })

	if n := countPrefix(bench.sys.Calls(), "wpa_supplicant "); n != 1 {
		t.Fatalf("wpa_supplicant ran %d times; want it kept", n)
	}

	next.Restart()
	bench.eventually("the join after the restart", func() bool { return bench.joinCount() == 2 })

	sessions := func() []string {
		m, _ := filepath.Glob(filepath.Join(bench.p.CtrlClient, "wpa_ctrl_*"))

		return m
	}

	bench.eventually("one control session left open", func() bool { return len(sessions()) == 1 })
}

func TestNoAPModeKeepsTheStationTrying(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "spotty")
	bench.save("home", "homepass1")
	bench.sys.apMode = false
	bench.sys.where["home"] = "ok"
	bench.sys.noIP = true
	bench.start()
	bench.eventually("the failed join", func() bool { return bench.exists("wifi-join-failed") })

	if bench.sys.called("hostapd") {
		t.Fatal("a phy without AP mode got hostapd")
	}

	bench.sys.mu.Lock()
	bench.sys.noIP = false
	bench.sys.mu.Unlock()
	bench.eventually("the late join", func() bool { return bench.exists("network-ready") && bench.joinCount() == 1 })

	if bench.exists("wifi-join-failed") {
		t.Fatal("the late join kept the failure")
	}
}

func TestNoInterfaceIsAProblem(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	os.RemoveAll(filepath.Join(bench.p.SysNet, "wlan0"))
	bench.save("home", "homepass1")
	bench.start()
	bench.eventually("the problem", func() bool { return strings.Contains(bench.lastProblem(), "never appeared") })

	if bench.sys.called("wpa_supplicant") || bench.sys.called("hostapd") {
		t.Fatal("brought something up without wlan0")
	}

	// The card comes back (a BCO that restarted): the speaker joins without a soundtapd restart.
	err := os.MkdirAll(filepath.Join(bench.p.SysNet, "wlan0"), 0o755)
	if err != nil {
		t.Fatal(err)
	}

	bench.sys.mu.Lock()
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.mu.Unlock()
	bench.eventually("the join once the interface is back", func() bool { return bench.joinCount() == 1 })
}

// The report that the interface never appeared goes when it is back, with the join or without one.
func TestMissingInterfaceReportIsClearedWhenItIsBack(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	// No setup AP after the failed join: it would report on its own and hide a stale report.
	bench.sys.apMode = false
	os.RemoveAll(filepath.Join(bench.p.SysNet, "wlan0"))
	bench.save("home", "homepass1")
	bench.start()
	bench.eventually("the problem", func() bool { return strings.Contains(bench.lastProblem(), "never appeared") })

	// Back, but the network is not in range: the join fails and says why, not "never appeared".
	err := os.MkdirAll(filepath.Join(bench.p.SysNet, "wlan0"), 0o755)
	if err != nil {
		t.Fatal(err)
	}

	bench.eventually("the stale report gone", func() bool {
		return !strings.Contains(bench.lastProblem(), "never appeared")
	})
}

// While the radio's processor is being flashed its interface is gone for minutes: that is
// waited out, not reported as a failed probe.
func TestMissingInterfaceDuringARadioFlashIsNotAProblem(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")

	var flashing atomic.Bool

	flashing.Store(true)

	bench.m.cfg.RadioBusy = flashing.Load
	os.RemoveAll(filepath.Join(bench.p.SysNet, "wlan0"))
	bench.save("home", "homepass1")
	bench.start()
	time.Sleep(500 * time.Millisecond) // several waits for the interface and pauses

	if p := bench.lastProblem(); p != "<none>" {
		t.Fatalf("problem %q while the radio is flashed", p)
	}

	// The flash ends and the card is still missing: now it is a problem.
	flashing.Store(false)
	bench.eventually("the problem", func() bool { return strings.Contains(bench.lastProblem(), "never appeared") })
}

// The missing interface is reported when it is found, not after the wait before the next try.
func TestNoInterfaceIsReportedBeforeTheRetryPause(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.m.cfg.Timing.ShortPause = time.Hour
	os.RemoveAll(filepath.Join(bench.p.SysNet, "wlan0"))
	bench.save("home", "homepass1")
	bench.start()
	bench.eventually("the problem", func() bool { return strings.Contains(bench.lastProblem(), "never appeared") })
}

func TestSetupAPFailureIsAProblem(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.sys.fail["hostapd"] = true
	bench.start()
	bench.eventually("the problem", func() bool { return strings.Contains(bench.lastProblem(), "hostapd failed") })

	if bench.exists("setup-ap") || exists(filepath.Join(bench.p.SysNet, "wlan1")) {
		t.Fatal("a failed AP left its interface or marker")
	}

	bench.sys.mu.Lock()
	bench.sys.fail = map[string]bool{"udhcpd": true}
	bench.sys.mu.Unlock()
	bench.m.Restart()

	// The failed AP is tried again, so its state comes and goes; what counts is that each
	// failure clears it, which a check right after the problem appears raced with.
	dnsd := filepath.Join(bench.p.Pid, "soundtap-dnsd.pid")
	bench.eventually("the udhcpd problem with the AP's state cleared", func() bool {
		return strings.Contains(bench.lastProblem(), "udhcpd failed") &&
			!bench.exists("setup-ap") && !bench.exists("network-ready") && !exists(dnsd)
	})
}

// With nothing saved, a setup AP that fails to open is tried again until it opens.
func TestSetupAPThatFailsIsTriedAgain(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.sys.fail["hostapd"] = true
	bench.start()
	bench.eventually("two tries", func() bool { return countPrefix(bench.sys.Calls(), "hostapd") >= 2 })

	bench.sys.mu.Lock()
	delete(bench.sys.fail, "hostapd")
	bench.sys.mu.Unlock()
	bench.eventually("the setup AP once hostapd works", func() bool {
		return bench.exists("setup-ap") && bench.exists("network-ready")
	})
	bench.eventually("the problem cleared", func() bool { return bench.lastProblem() == "" })
}

func TestSoundtapdThatDoesNotAnswerHoldsBackTheLeases(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.m.cfg.Ready = func() bool { return false }
	bench.start()
	bench.eventually("the problem", func() bool { return strings.Contains(bench.lastProblem(), "does not answer") })

	if bench.sys.called("udhcpd") {
		t.Fatal("leases handed out before the setup page answers")
	}
}

func TestLongSpeakerNameFallsBackForTheSSID(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")

	bench.m.cfg.SetupSSID = func() string { return strings.Repeat("é", 17) } // 34 bytes
	if got := bench.m.setupSSID(); got != APFallback {
		t.Fatalf("ssid = %q", got)
	}
}

// A setup AP that fails after a failed join is not the end: the saved network is tried
// again, and joins once the router is back.
func TestFailedSetupAPAfterAFailedJoinTriesAgain(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.keys["home"] = "homepass1"
	bench.sys.fail["hostapd"] = true
	bench.start()
	bench.eventually("the AP problem", func() bool { return strings.Contains(bench.lastProblem(), "hostapd failed") })

	bench.sys.mu.Lock()
	bench.sys.fail = map[string]bool{}
	bench.sys.where["home"] = "ok"
	bench.sys.mu.Unlock()
	bench.eventually("the join on a retry", func() bool { return bench.joinCount() == 1 })
}

// wpa_supplicant that does not start opens the setup AP until the next try, not for good.
func TestSupplicantThatDoesNotStartIsTriedAgain(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.fail["wpa_supplicant"] = true
	bench.start()
	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })

	bench.sys.mu.Lock()
	bench.sys.fail = map[string]bool{}
	bench.sys.mu.Unlock()
	bench.eventually("the join on a retry", func() bool { return bench.joinCount() == 1 && !bench.exists("setup-ap") })
}

// A speaker that is joined when its router goes away opens the setup AP once the link has
// been down for Timing.ShortPause and a new join found nothing: wpa_supplicant alone would
// scan for the network forever.
func TestJoinedSpeakerOpensTheSetupAPWhenTheNetworkGoes(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	bench.sys.mu.Lock()
	bench.sys.where["home"] = "gone"
	sup := bench.sys.sup
	bench.sys.mu.Unlock()

	sup.mu.Lock()
	sup.connected, sup.state = false, "SCANNING"
	sup.mu.Unlock()

	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })
}

// A joined speaker whose link stays up but whose DHCP server stops answering (the router back
// from a power cut before its DHCP is) is not left addressless: after Timing.Join it starts over,
// and with no other network to join the setup AP opens.
func TestJoinedSpeakerThatLosesItsAddressOpensTheSetupAP(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	bench.sys.mu.Lock()
	bench.sys.noIP = true
	bench.sys.mu.Unlock()

	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })
}

// A joined speaker that starts over after a lost link does not leave the old wpa_supplicant
// behind it. On the ST20 one outlived its SIGTERM, letting go of the BCO, and held its control
// socket past Timing.Gone; the new one exited 255 and the setup AP took the radio for a minute
// with the saved network in range (2026-12-05). It is killed, and the new one joins.
func TestStartingOverKillsASupplicantThatLingers(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	bench.sys.mu.Lock()
	bench.sys.lingers = true
	sup := bench.sys.sup
	old := slices.Collect(maps.Keys(bench.sys.servers))
	bench.sys.mu.Unlock()

	sup.mu.Lock()
	sup.stuck, sup.connected, sup.state = true, false, "SCANNING"
	sup.mu.Unlock()

	bench.eventually("the join after starting over", func() bool { return bench.joinCount() == 2 })

	if n := countPrefix(bench.sys.Calls(), "hostapd"); n != 0 {
		t.Errorf("the setup AP opened %d times with the saved network in range", n)
	}

	if len(old) != 1 || !slices.Contains(bench.sys.Signals(), fmt.Sprintf("%d %s", old[0], syscall.SIGKILL)) {
		t.Errorf("the lingering wpa_supplicant %v was not killed: signals %q", old, bench.sys.Signals())
	}
}

// A wpa_supplicant start that fails for a reason of the moment (the interface not up yet) is
// tried once more before the setup AP takes the radio from the saved network.
func TestSupplicantStartFailingOnceIsTriedBeforeTheSetupAP(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.sys.busy = 2 // the pmf=1 start and the bare one
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	if n := countPrefix(bench.sys.Calls(), "hostapd"); n != 0 {
		t.Errorf("the setup AP opened %d times for one failed start", n)
	}
}

// A wpa_supplicant that dies after the join is brought up again and joins again.
func TestSupplicantThatDiesIsBroughtBack(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.save("home", "homepass1")
	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the join", func() bool { return bench.joinCount() == 1 })

	bench.sys.mu.Lock()
	for pid, srv := range bench.sys.servers {
		srv.Close() // the crash: the process and its control socket are gone
		delete(bench.sys.servers, pid)
		delete(bench.sys.alive, pid)
	}
	bench.sys.mu.Unlock()
	bench.eventually("the second join", func() bool { return bench.joinCount() == 2 })
}

// A setup AP daemon that ends takes its pid file along: its pid, once reused, is never
// stopped as dnsd.
func TestAnEndedDaemonTakesItsPidFileAlong(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	bench.start()
	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })

	dnsd := filepath.Join(bench.p.Pid, "soundtap-dnsd.pid")

	pid := readPid(dnsd)
	if pid == 0 {
		t.Fatal("no dnsd pid file")
	}

	bench.sys.end(pid)
	bench.eventually("the pid file gone", func() bool { return !exists(dnsd) })
}

func (r *rig) write(path string, recs ...Record) {
	r.t.Helper()

	var err error
	if strings.HasSuffix(path, ".known") {
		err = Remember(path, recs...)
	} else {
		err = WriteConf(path, recs[0])
	}

	if err != nil {
		r.t.Fatal(err)
	}
}

// A saved network that is there but refuses the speaker (a bad key management, say) holds
// wpa_supplicant on it for the whole join. Another saved network in range is joined before the
// setup AP opens, also when wifi.conf.good is the refusing network itself (it was saved again).
func TestARefusingNetworkGivesWayToAnotherSavedOneInRange(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "spotty")
	home, cafe := NewRecord("home", "", "homepass1"), NewRecord("cafe", "", "cafepass1")
	bench.write(bench.conf, home)
	bench.write(bench.conf+".good", home)
	bench.write(bench.conf+".known", home, cafe)
	bench.sys.where["home"] = "refused"
	bench.sys.where["cafe"] = "ok"
	bench.sys.keys["cafe"] = "cafepass1"
	bench.sys.scan = []string{"home", "cafe"}
	bench.start()
	bench.eventually("the join of the other network", func() bool { return bench.joinCount() == 1 })

	if bench.sys.called("hostapd") {
		t.Error("the setup AP opened although another saved network was in range")
	}

	if got := bench.read(bench.conf); got != string(ConfBytes(cafe)) {
		t.Errorf("wifi.conf = %q; want the network that joined", got)
	}

	if got := bench.read(filepath.Join(bench.p.State, "wifi-join-failed")); got != "" {
		t.Errorf("join failed = %q after the join", got)
	}
}

// A network that associates and then sends the speaker away for its key management (not only a
// wrong password) gives way to another saved network in range without the setup AP: on the
// WL1835 models wpa_supplicant sees the deauthentication after ASSOCIATED, on the ST20 the BCO
// reports it as a refused connect (status 1) or as security it cannot join (43).
func TestAssociatedThenRefusedGivesWayToAnotherSavedNetwork(t *testing.T) {
	t.Parallel()

	for _, run := range []struct{ variant, verdict string }{
		{"binky", "kicked"}, {"rhino", "kicked"}, {"spotty", "kicked_bco"}, {"spotty", "refused"},
	} {
		t.Run(run.variant+"/"+run.verdict, func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, run.variant)
			lab, cafe := NewRecord("lab", "", "labpass12"), NewRecord("cafe", "", "cafepass1")
			bench.write(bench.conf, lab)
			bench.write(bench.conf+".known", lab, cafe)
			bench.sys.where["lab"] = run.verdict
			bench.sys.where["cafe"] = "ok"
			bench.sys.keys["cafe"] = "cafepass1"
			bench.sys.scan = []string{"lab", "cafe"}
			bench.start()
			bench.eventually("the join of the other network", func() bool { return bench.joinCount() == 1 })
			bench.stop()

			if bench.sys.called("hostapd") {
				t.Error("the setup AP opened although another saved network was in range")
			}

			if got := bench.read(bench.conf); got != string(ConfBytes(cafe)) {
				t.Errorf("wifi.conf = %q; want the network that joined", got)
			}
		})
	}
}

// A saved WEP or WPA2 network never falls back to an older open profile of the same SSID: the
// open access point of that name is not joined, wifi.conf keeps what was saved, and the setup AP
// opens. Another saved network shown with other security than it was saved with is not tried
// either.
func TestASavedProfileNeverFallsBackToAnOpenOneOfItsSSID(t *testing.T) {
	t.Parallel()

	for _, saved := range []Record{NewRecord("lab", SecurityWEP, "abcde"), NewRecord("lab", "", "labpass12")} {
		t.Run(saved.security(), func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "spotty")
			bench.write(bench.conf, saved)
			bench.write(bench.conf+".good", NewRecord("lab", "", ""))
			bench.write(bench.conf+".known", NewRecord("lab", "", ""), NewRecord("cafe", "", ""))
			bench.sys.setAir("lab", "ok", "open", "")
			bench.sys.setAir("cafe", "ok", "psk", "")
			bench.sys.scan = []string{"lab", "cafe"}
			bench.start()
			bench.eventually("the setup AP twice", func() bool {
				return countPrefix(bench.sys.Calls(), "hostapd ") >= 2
			})
			bench.stop()

			if bench.joinCount() != 0 {
				t.Error("joined an open network for a protected profile")
			}

			if got := bench.read(bench.conf); got != string(ConfBytes(saved)) {
				t.Errorf("wifi.conf = %q; want the saved profile", got)
			}
		})
	}
}

// Saving the network again as WPA2 after it was WEP replaces the profile: when the router, still
// restarting with its new settings, is not there for the first join, the old WEP profile in
// wifi.conf.good does not take the new one's place, and the WPA2 network joins once it is back.
func TestAResaveAsWPA2IsWhatJoins(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "spotty")
	wep, wpa2 := NewRecord("lab", SecurityWEP, "abcde"), NewRecord("lab", "", "labpass12")
	bench.write(bench.conf+".good", wep)
	bench.write(bench.conf+".known", wep)

	err := Save(bench.conf, wpa2)
	if err != nil {
		t.Fatal(err)
	}

	bench.sys.scan = []string{"lab"}
	bench.start()
	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })
	bench.sys.setAir("lab", "ok", "psk", "labpass12")
	bench.eventually("the WPA2 join", func() bool { return bench.joinCount() == 1 })

	if got := bench.read(bench.conf); got != string(ConfBytes(wpa2)) {
		t.Errorf("wifi.conf = %q; want the WPA2 profile", got)
	}

	if got := bench.read(bench.conf + ".known"); got != wpa2.Line()+"\n" {
		t.Errorf("known = %q; want the WPA2 profile alone", got)
	}

	for _, c := range bench.sys.supServer().Commands() {
		if strings.Contains(c, "wep_key") {
			t.Errorf("the WPA2 join set a WEP key: %q", c)
		}
	}
}

// bssMatches takes a scanned BSS for a saved network only with the security it was saved with.
func TestBSSMatchesTheSavedSecurity(t *testing.T) {
	t.Parallel()

	flags := map[string]string{
		"open": "[ESS]", "wep": "[WEP][ESS]", "wpa2": "[WPA2-PSK-CCMP][ESS]", "wpa3": "[RSN-SAE-CCMP][ESS]",
	}

	for _, test := range []struct {
		rec  Record
		want string // the flags it matches, by name
	}{
		{NewRecord("n", "", ""), "open"},
		{NewRecord("n", SecurityWEP, "abcde"), "wep"},
		{NewRecord("n", "", "password1"), "wpa2"},
		{NewRecord("n", "", strings.Repeat("ab", 32)), "wpa2"},
	} {
		saved, err := decode(test.rec)
		if err != nil {
			t.Fatal(err)
		}

		for name, f := range flags {
			got := bssMatches(wpactrl.BSS{BSSID: "", Freq: 2437, Signal: -50, Flags: f, SSID: "n"}, &saved)
			if want := slices.Contains(strings.Fields(test.want), name); got != want {
				t.Errorf("%+v on %s: %v, want %v", test.rec, name, got, want)
			}
		}

		if bssMatches(wpactrl.BSS{BSSID: "", Freq: 2437, Signal: -50, Flags: flags["wpa2"], SSID: "m"}, &saved) {
			t.Errorf("%+v matched another SSID", test.rec)
		}
	}
}

func TestRSNRequiresPMF(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		ie   string
		want bool
	}{
		{"30140100000fac040100000fac040100000fac024000", true},
		{"30140100000fac040100000fac040100000fac028000", false},
		{"30140100000fac040100", false},
	} {
		if got := rsnRequiresPMF(testCase.ie); got != testCase.want {
			t.Errorf("RSN %s: got %v, want %v", testCase.ie, got, testCase.want)
		}
	}
}

func TestPMFJoinFailureReason(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct{ name, phy, want string }{
		{"unsupported", "Supported interface modes:\n * AP\nSupported Ciphers:\n * 00-0f-ac:4", "pmf_required"},
		{"capable", "Supported interface modes:\n * AP\nSupported Ciphers:\n * 00-0f-ac:6", "timeout"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "rhino")
			bench.save("home", "homepass1")
			bench.sys.scan = []string{"home"}
			bench.sys.iwPhy = testCase.phy
			bench.sys.bssIE = "30140100000fac040100000fac040100000fac02c000"
			bench.start()
			bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })

			got := strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-join-failed")))
			if got != testCase.want {
				t.Fatalf("join failed = %q, want %q", got, testCase.want)
			}
		})
	}
}

// wpa_supplicant prints an SSID escaped (printf_encode): a name with a UTF-8 apostrophe, as an
// iPhone's hotspot has, with a quote or a backslash, or 32 bytes of accented letters must still be
// found in its scan. Unescaped, the other saved network in range was never tried and the setup AP
// opened instead, and a network that was there but never answered read as not found.
func TestSavedNetworksWithOddNamesAreFoundInTheScan(t *testing.T) {
	t.Parallel()

	for _, name := range []string{
		"Stein’s iPhone", `Say "hi"`, `back\slash`, strings.Repeat("é", MaxSSIDBytes/len("é")), "tab\there",
	} {
		t.Run("other saved network", func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "spotty")
			home, other := NewRecord("home", "", "homepass1"), NewRecord(name, "", "otherpass1")
			bench.write(bench.conf, home)
			bench.write(bench.conf+".good", home)
			bench.write(bench.conf+".known", home, other)
			bench.sys.where["home"] = "refused"
			bench.sys.where[name] = "ok"
			bench.sys.keys[name] = "otherpass1"
			bench.sys.scan = []string{"home", name}
			bench.start()
			bench.eventually("the join of "+name, func() bool { return bench.joinCount() == 1 })

			if bench.sys.called("hostapd") {
				t.Errorf("%q: the setup AP opened although the saved network was in range", name)
			}
		})

		t.Run("in range, never answers", func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "rhino")
			bench.save(name, "homepass1")
			bench.sys.scan = []string{name}
			bench.start()
			bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") })

			got := strings.TrimSpace(bench.read(filepath.Join(bench.p.State, "wifi-join-failed")))
			if got != "timeout" {
				t.Errorf("%q: join failed = %q, want timeout", name, got)
			}
		})
	}
}

// A network saved while a join is finishing (the settings page reached over the LAN or eth0)
// is the owner's newest choice: the join that read wifi.conf before it must not write the
// network it joined over it, nor keep the new, untried settings as wifi.conf.good, the network
// to fall back to when a join fails. The restart that follows the save joins it.
func TestASaveDuringAJoinIsKept(t *testing.T) {
	t.Parallel()

	home, cafe, fresh := NewRecord("home", "", "homepass1"), NewRecord("cafe", "", "cafepass1"),
		NewRecord("fresh", "", "freshpass1")

	for _, row := range []struct {
		name               string
		joinedID           int    // the network wpa_supplicant joined: 0 home (wifi.conf), 1 cafe
		saved              Record // what the owner saved during the join; zero for no save
		wantConf, wantGood Record
	}{
		{"another saved network joined", 1, fresh, fresh, Record{}},
		{"wifi.conf's network joined", 0, fresh, fresh, Record{}},
		{"no save: another network becomes wifi.conf", 1, Record{}, cafe, cafe},
		{"no save: wifi.conf is kept as good", 0, Record{}, home, home},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "rhino")
			bench.write(bench.conf, home)

			srv := wpactrltest.Listen(t, wpactrltest.ShortDir(t), "wlan9", func(cmd string) string {
				if cmd == "STATUS" {
					return fmt.Sprintf("wpa_state=COMPLETED\nid=%d\n", row.joinedID)
				}

				return "OK\n"
			})

			conn, err := wpactrl.Dial(srv.Path, filepath.Dir(srv.Path))
			if err != nil {
				t.Fatal(err)
			}

			defer conn.Close()

			if row.saved != (Record{}) {
				err = Save(bench.conf, row.saved)
				if err != nil {
					t.Fatal(err)
				}
			}

			sess := &session{conn: conn, records: map[int]Record{0: home, 1: cafe}}
			bench.m.joined(t.Context(), sess, bench.conf, home, &joinResult{assoc: 1, took: 2})

			if got := ParseConf([]byte(bench.read(bench.conf))); got != row.wantConf {
				t.Errorf("wifi.conf = %+v, want %+v", got, row.wantConf)
			}

			if got := ParseConf([]byte(bench.read(bench.conf + ".good"))); got != row.wantGood {
				t.Errorf("wifi.conf.good = %+v, want %+v", got, row.wantGood)
			}

			joined := []Record{home, cafe}[row.joinedID]
			if known := ParseKnown([]byte(bench.read(bench.conf + ".known"))); len(known) == 0 || known[0] != joined {
				t.Errorf("known = %+v, want %+v first", known, joined)
			}
		})
	}
}
