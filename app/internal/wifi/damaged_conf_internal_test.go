// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wifi

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A wifi.conf that is damaged, with the owner's network still in wifi.conf.good or
// wifi.conf.known, must not send the speaker to its setup AP for good: the network that worked
// last is joined, wifi.conf names it again and the damaged file is kept beside it.
func TestADamagedWifiConfJoinsTheLastNetworkThatWorked(t *testing.T) {
	t.Parallel()

	home := NewRecord("home", "", "homepass1")

	rows := []struct {
		name    string
		damage  func(t *testing.T, conf string)
		noGood  bool // only wifi.conf.known holds the network
		noTrace bool // nothing to keep a copy of
	}{
		{name: "empty", damage: func(t *testing.T, conf string) { t.Helper(); writeRaw(t, conf, "") }},
		{name: "not a wifi.conf", damage: func(t *testing.T, conf string) { t.Helper(); writeRaw(t, conf, "\x00\x00\xff{]") }},
		{name: "cut off in the name's key", damage: func(t *testing.T, conf string) { t.Helper(); writeRaw(t, conf, "SSID_B") }},
		{name: "cut off after the name's key", damage: func(t *testing.T, conf string) { t.Helper(); writeRaw(t, conf, "SSID_B64=") }},
		{name: "a name that does not decode", damage: func(t *testing.T, conf string) {
			t.Helper()
			writeRaw(t, conf, "SSID_B64=aG9tZ\nPSK_B64=\n")
		}},
		{name: "a password that does not decode", damage: func(t *testing.T, conf string) {
			t.Helper()
			writeRaw(t, conf, "SSID_B64="+home.SSIDB64+"\nPSK_B64=!!\n")
		}},
		{name: "a directory", damage: func(t *testing.T, conf string) {
			t.Helper()

			err := os.Mkdir(conf, 0o700)
			if err != nil {
				t.Fatal(err)
			}
		}},
		{name: "missing", damage: func(*testing.T, string) {}, noTrace: true},
		{name: "empty, only the known list left", noGood: true, damage: func(t *testing.T, conf string) {
			t.Helper()
			writeRaw(t, conf, "")
		}},
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			bench := newRig(t, "rhino")
			if !row.noGood {
				bench.write(bench.conf+".good", home)
			}

			bench.write(bench.conf+".known", home)
			row.damage(t, bench.conf)

			bench.sys.where["home"] = "ok"
			bench.sys.keys["home"] = "homepass1"
			bench.start()
			bench.eventually("the join of the network that worked last", func() bool { return bench.joinCount() == 1 })

			if bench.sys.called("hostapd") {
				t.Error("the setup AP opened although the owner's network is saved")
			}

			if got := ParseConf([]byte(bench.read(bench.conf))); got != home {
				t.Errorf("wifi.conf = %+v; want the network that worked last", got)
			}

			if _, err := os.Lstat(bench.conf + ".corrupt"); (err == nil) == row.noTrace {
				t.Errorf("kept copy of the damaged wifi.conf: %v", err)
			}
		})
	}
}

// A wifi.conf that says "no network" is the owner's choice (a factory reset, the last network
// forgotten): nothing that is left beside it is joined in its place.
func TestAWifiConfWithoutANetworkStaysWithoutOne(t *testing.T) {
	t.Parallel()

	bench := newRig(t, "rhino")
	home := NewRecord("home", "", "homepass1")
	bench.write(bench.conf, Record{})
	bench.write(bench.conf+".good", home)
	bench.write(bench.conf+".known", home)

	none := bench.read(bench.conf)

	bench.sys.where["home"] = "ok"
	bench.sys.keys["home"] = "homepass1"
	bench.start()
	bench.eventually("the setup AP", func() bool { return bench.exists("setup-ap") && bench.exists("network-ready") })

	time.Sleep(3 * bench.m.cfg.Timing.LongPause)

	if bench.sys.called("wpa_supplicant") {
		t.Error("a join was tried although wifi.conf names no network")
	}

	if got := bench.read(bench.conf); got != none {
		t.Errorf("wifi.conf = %q; want it left as it was", got)
	}

	if left, _ := filepath.Glob(bench.conf + ".corrupt*"); len(left) != 0 {
		t.Errorf("a wifi.conf without a network was moved aside: %v", left)
	}
}

func writeRaw(t *testing.T, path, text string) {
	t.Helper()

	err := os.WriteFile(path, []byte(text), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}
