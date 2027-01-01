// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/testexec"
)

func TestParseScanResults(t *testing.T) {
	t.Parallel()

	out := "bssid / frequency / signal level / flags / ssid\n" +
		"aa:bb:cc:dd:ee:ff\t2412\t-45\t[WPA2-PSK-CCMP][ESS]\tHomeNet\n" +
		"11:22:33:44:55:66\t5180\t-82\t[ESS]\tOpenCafe\n" +
		"22:33:44:55:66:77\t2462\t-90\t[ESS]\tHomeNet\n" + // weaker duplicate must not replace strongest
		"77:88:99:aa:bb:cc\t2437\t-60\t[WPA2-PSK]\t\n" // hidden ssid -> dropped

	nets := parseScanResults(out)
	if len(nets) != 2 {
		t.Fatalf("got %d networks, want 2 (hidden dropped): %+v", len(nets), nets)
	}

	if nets[0].SSID != "HomeNet" || !nets[0].Secure || nets[0].Signal != "excellent" {
		t.Fatalf("HomeNet parsed wrong: %+v", nets[0])
	}

	if nets[1].SSID != "OpenCafe" || nets[1].Secure {
		t.Fatalf("OpenCafe should be open: %+v", nets[1])
	}

	// WEP (ADR 0136): Privacy without WPA; a WPA3 network is secure and not WEP
	nets = parseScanResults("bssid / frequency / signal level / flags / ssid\n" +
		"aa:bb:cc:dd:ee:01\t2412\t-50\t[WEP][ESS]\tOld\n" +
		"aa:bb:cc:dd:ee:02\t2412\t-55\t[RSN-SAE-CCMP][ESS]\tNew\n")
	if len(nets) != 2 || !nets[0].Secure || !nets[0].WEP || !nets[1].Secure || nets[1].WEP {
		t.Fatalf("WEP and SAE parsed wrong: %+v", nets)
	}

	// The setup page shows, and saves, the name itself, not wpa_supplicant's escapes.
	nets = parseScanResults("bssid / frequency / signal level / flags / ssid\n" +
		"aa:bb:cc:dd:ee:01\t2412\t-50\t[ESS]\tStein\\xe2\\x80\\x99s iPhone\n")
	if len(nets) != 1 || nets[0].SSID != "Stein\u2019s iPhone" {
		t.Fatalf("escaped SSID parsed wrong: %+v", nets)
	}
}

func TestCheckWifiTakesWEPKeys(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"abcde", "0123456789abc", "A1B2C3D4E5", strings.Repeat("0f", 13)} {
		err := CheckWifi("Old", "wep", key)
		if err != nil {
			t.Errorf("%q: %v", key, err)
		}
	}

	spk := New()

	var gotSecurity, gotKey string

	spk.OnWifiProfile(func(_, security, psk string) error {
		gotSecurity, gotKey = security, psk

		return nil
	})

	err := spk.SetWifi(context.Background(), "Old", "wep", "abcde")
	if err != nil || gotSecurity != "wep" || gotKey != "abcde" {
		t.Fatalf("SetWifi(wep) = %v; saved %q %q", err, gotSecurity, gotKey)
	}
}

func TestSetWifiValidatesAndPropagatesPersistenceFailure(t *testing.T) {
	t.Parallel()

	spk := New()
	spk.OnWifiProfile(func(string, string, string) error { return errDiskFull })

	err := spk.SetWifi(context.Background(), "Home", "wpa_or_wpa2", "password1")
	if err == nil {
		t.Fatal("SetWifi ignored persistence failure")
	}

	for _, test := range []struct{ ssid, security, password string }{
		{"Home\nnetwork={}", "wpa_or_wpa2", "password1"},
		{"Home", "wpa_or_wpa2", "short"},
		{"Home", "wep", "password1"},  // not a WEP key
		{"Home", "wep", "abcd"},       // four characters
		{"Home", "wep", "zz23456789"}, // ten characters that are not hex
		{"Home", "none", "unexpected"},
	} {
		err := New().SetWifi(context.Background(), test.ssid, test.security, test.password)
		if err == nil {
			t.Fatalf("SetWifi(%q, %q) accepted invalid input", test.ssid, test.security)
		}
	}
}

func TestParseScanResultsEmpty(t *testing.T) {
	t.Parallel()

	if got := parseScanResults(""); len(got) != 0 {
		t.Fatalf("empty scan should yield no networks, got %+v", got)
	}
}

func TestParseIWScan(t *testing.T) {
	t.Parallel()

	out := `BSS aa:bb:cc:dd:ee:ff(on wlan0)
	signal: -72.00 dBm
	capability: ESS Privacy (0x0411)
	SSID: HomeNet
	RSN:
BSS 11:22:33:44:55:66(on wlan0)
	signal: -41.00 dBm
	capability: ESS (0x0401)
	SSID: Cafe
BSS 77:88:99:aa:bb:cc(on wlan0)
	signal: -35.00 dBm
	SSID: HomeNet
	RSN:
`

	nets := parseIWScan(out)
	if len(nets) != 2 || nets[0].SSID != "HomeNet" || !nets[0].Secure || nets[0].Signal != "excellent" {
		t.Fatalf("iw scan parsed wrong: %+v", nets)
	}

	if nets[1].SSID != "Cafe" || nets[1].Secure {
		t.Fatalf("open network parsed wrong: %+v", nets[1])
	}

	nets = parseIWScan("BSS aa:bb:cc:dd:ee:ff(on wlan0)\n\tsignal: -50.00 dBm\n" +
		"\tcapability: ESS Privacy (0x0411)\n\tSSID: Old\n")
	if len(nets) != 1 || !nets[0].Secure || !nets[0].WEP || nets[0].Signal == "" {
		t.Fatalf("WEP network parsed wrong: %+v", nets)
	}
}

func TestSetWifiUsesByteLimitsAndPreservesSSIDSpaces(t *testing.T) {
	t.Parallel()

	spk := New()

	var saved string

	spk.OnWifiProfile(func(ssid, _, _ string) error {
		saved = ssid

		return nil
	})

	err := spk.SetWifi(context.Background(), " Home ", "wpa_or_wpa2", "password1")
	if err != nil || saved != " Home " {
		t.Fatalf("legal SSID spaces not preserved: saved=%q err=%v", saved, err)
	}

	err = spk.SetWifi(context.Background(), "Home", "wpa_or_wpa2", "éééééééééééééééééééééééééééééééé")
	if err == nil {
		t.Fatal("multibyte password over 63 octets accepted")
	}
}

func TestBCOWifiModeDoesNotSetSCMWifi(t *testing.T) {
	t.Setenv("SOUNDTAP_WIFI_MODE", "bco")

	spk := New()

	err := spk.SetWifi(context.Background(), "ssid", "wpa_or_wpa2", "pw")
	if err == nil {
		t.Fatal("SetWifi in bco mode succeeded; want error")
	}
}

// In setup mode the scan comes from the Wi-Fi manager's cache at once: a live scan stops the BCO's
// beacons and outlasts the UI's 8 s deadline.
func TestScanWifiInSetupModeAnswersFromTheCache(t *testing.T) {
	dir := t.TempDir()
	for _, tool := range []string{"iw"} {
		err := testexec.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
		if err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", dir)
	t.Setenv("SOUNDTAP_WIFI_MODE", "scm")

	spk := New()
	spk.wifiFiles.setupAPMarker, spk.wifiFiles.scanCache = filepath.Join(dir, "setup-ap"), filepath.Join(dir, "scan")

	err := os.WriteFile(spk.wifiFiles.setupAPMarker, nil, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	cached := []byte("BSS aa:bb:cc:dd:ee:ff(on wlan0)\n\tsignal: -50.00 dBm\n\tSSID: Home\n")

	err = os.WriteFile(spk.wifiFiles.scanCache, cached, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	nets, err := spk.ScanWifi(ctx)
	if err != nil || len(nets) != 1 || nets[0].SSID != "Home" {
		t.Fatalf("setup-mode scan = %+v, %v; want the cached Home at once", nets, err)
	}
}

// fakeTools puts scripts on PATH under the given names.
func fakeTools(t *testing.T, tools map[string]string) {
	t.Helper()

	dir := t.TempDir()
	for name, script := range tools {
		err := testexec.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755)
		if err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("SOUNDTAP_WIFI_MODE", "scm")
}

const iwTwoNetworks = "printf 'BSS aa:bb:cc:dd:ee:01(on wlan0)\\n\\tsignal: -50.00 dBm\\n\\tSSID: Home\\n" +
	"BSS aa:bb:cc:dd:ee:02(on wlan0)\\n\\tsignal: -60.00 dBm\\n\\tSSID: Neighbour\\n'"

// After idle minutes wpa_supplicant's table holds only the current network; a survey must
// not stop at that.
//
//nolint:paralleltest // fakeTools sets PATH.
func TestScanWifiSurveysInsteadOfReadingTheAgedTable(t *testing.T) {
	fakeTools(t, map[string]string{"iw": iwTwoNetworks})

	spk := New()
	fakeSupplicant(t, spk, func(cmd string) string {
		if cmd == "SCAN_RESULTS" {
			return "bssid / frequency / signal level / flags / ssid\naa:bb:cc:dd:ee:01\t2412\t-50\t[ESS]\tHome\n"
		}

		return ""
	})

	nets, err := spk.ScanWifi(context.Background())
	if err != nil || len(nets) != 2 {
		t.Fatalf("scan = %+v, %v; want both networks", nets, err)
	}
}

//nolint:paralleltest // fakeTools sets PATH.
func TestScanWifiWaitsForARunningScan(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "tried")
	fakeTools(t, map[string]string{
		"iw": "[ -e " + marker + " ] || { : > " + marker +
			"; echo 'command failed: Resource busy (-16)' >&2; exit 240; }\n" + iwTwoNetworks,
	})

	nets, err := New().ScanWifi(context.Background())
	if err != nil || len(nets) != 2 {
		t.Fatalf("scan = %+v, %v; want the retry's two networks", nets, err)
	}
}

// The ST20's driver finishes before iw listens, and iw then never returns.
//
//nolint:paralleltest // fakeTools sets PATH.
func TestScanWifiReadsTheResultsWhenIwMissesTheEnd(t *testing.T) {
	spk := New()
	spk.iwScanWait = 100 * time.Millisecond

	fakeTools(t, map[string]string{
		"iw": `[ "$4" = dump ] || exec sleep 30` + "\n" + iwTwoNetworks,
	})

	nets, err := spk.ScanWifi(context.Background())
	if err != nil || len(nets) != 2 {
		t.Fatalf("scan = %+v, %v; want the two networks of the dump", nets, err)
	}
}

// iw prints the kernel's whole cache, which keeps a BSS 30 s after it was last heard: a
// network switched off, and an older entry of a network with its former security, stronger
// than the one this survey heard, must not be listed.
//
//nolint:paralleltest // fakeTools sets PATH.
func TestScanWifiListsOnlyWhatTheSurveyHeard(t *testing.T) {
	fakeTools(t, map[string]string{
		"iw": "printf '" +
			"BSS 02:00:00:00:00:01(on wlan0)\\n\\tlast seen: 30000 ms ago\\n" +
			"\\tsignal: -40.00 dBm\\n\\tSSID: Home\\n" +
			"BSS 02:00:00:00:00:02(on wlan0)\\n\\tlast seen: 20 ms ago\\n" +
			"\\tsignal: -70.00 dBm\\n\\tSSID: Home\\n\\tRSN:\\n" +
			"BSS 02:00:00:00:00:03(on wlan0)\\n\\tlast seen: 18700 ms ago\\n" +
			"\\tsignal: -50.00 dBm\\n\\tSSID: Gone\\n" +
			"BSS 02:00:00:00:00:04(on wlan0)\\n\\tsignal: -60.00 dBm\\n\\tSSID: Neighbour\\n" +
			"BSS 02:00:00:00:00:05(on wlan0) -- associated\\n\\tlast seen: 60000 ms ago\\n" +
			"\\tsignal: -80.00 dBm\\n\\tSSID: Joined\\n'",
	})

	nets, err := New().ScanWifi(context.Background())
	if err != nil || len(nets) != 3 || nets[0].SSID != "Neighbour" || nets[1].SSID != "Home" || !nets[1].Secure ||
		nets[2].SSID != "Joined" {
		t.Fatalf("scan = %+v, %v; want Neighbour without a last seen, Home secured as heard now, and Joined", nets, err)
	}

	// all of it older than the survey: nothing, not the older tables
	fakeTools(t, map[string]string{
		"iw": "printf 'BSS 02:00:00:00:00:03(on wlan0)\\n\\tlast seen: 18700 ms ago\\n\\tSSID: Gone\\n'",
	})

	spk := New()
	dir := t.TempDir()
	spk.wifiFiles.wpaPath, spk.wifiFiles.scanCache = filepath.Join(dir, "none"), filepath.Join(dir, "scan")

	err = os.WriteFile(spk.wifiFiles.scanCache, []byte("BSS 02:00:00:00:00:03(on wlan0)\n\tSSID: Gone\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	nets, err = spk.ScanWifi(context.Background())
	if err != nil || len(nets) != 0 {
		t.Fatalf("scan = %+v, %v; want nothing", nets, err)
	}

	// the scan the Wi-Fi manager captured keeps everything: its ages count from the capture
	if got := parseIWScan("BSS 02:00:00:00:00:03(on wlan0)\n\tlast seen: 18700 ms ago\n\tSSID: Gone\n"); len(got) != 1 {
		t.Fatalf("cached scan = %+v; want Gone", got)
	}
}

//nolint:paralleltest // fakeTools sets PATH.
func TestScanWifiFallsBackToTheTable(t *testing.T) {
	fakeTools(t, map[string]string{
		"iw": "echo 'command failed: No such device (-19)' >&2; exit 237",
	})

	spk := New()
	fakeSupplicant(t, spk, func(cmd string) string {
		if cmd == "SCAN_RESULTS" {
			return "bssid / frequency / signal level / flags / ssid\naa:bb:cc:dd:ee:01\t2412\t-50\t[ESS]\tHome\n"
		}

		return ""
	})

	nets, err := spk.ScanWifi(context.Background())
	if err != nil || len(nets) != 1 || nets[0].SSID != "Home" {
		t.Fatalf("scan = %+v, %v; want Home from the table", nets, err)
	}
}

// The pick list comes strongest first; a network without a measured level goes last.
func TestScansSortStrongestFirst(t *testing.T) {
	t.Parallel()

	iw := "BSS 01(on wlan0)\n\tsignal: -80.00 dBm\n\tSSID: Far\n" +
		"BSS 02(on wlan0)\n\tsignal: 0.00 dBm\n\tSSID: Unknown\n" +
		"BSS 03(on wlan0)\n\tsignal: -50.00 dBm\n\tSSID: Near\n"

	got := parseIWScan(iw)
	if len(got) != 3 || got[0].SSID != "Near" || got[1].SSID != "Far" || got[2].SSID != "Unknown" {
		t.Fatalf("iw order = %+v; want Near, Far, Unknown", got)
	}

	wpa := "bssid / frequency / signal level / flags / ssid\n" +
		"aa\t2412\t-85\t[ESS]\tFar\n" +
		"bb\t2412\t-40\t[ESS]\tNear\n"
	if got := parseScanResults(wpa); len(got) != 2 || got[0].SSID != "Near" {
		t.Fatalf("wpa_cli order = %+v; want Near first", got)
	}
}

// SSID bytes are significant: " Home " and "Home" are two networks.
func TestScanParsersKeepSSIDSpaces(t *testing.T) {
	t.Parallel()

	wpa := "bssid / frequency / signal level / flags / ssid\n" +
		"aa:aa:aa:aa:aa:01\t2412\t-40\t[ESS]\t Home \n" +
		"aa:aa:aa:aa:aa:02\t2412\t-50\t[ESS]\tHome\r\n"

	got := parseScanResults(wpa)
	if len(got) != 2 || got[0].SSID != " Home " || got[1].SSID != "Home" {
		t.Fatalf("wpa_cli scan = %+v", got)
	}
	// iw escapes a leading/trailing space (and backslash) as \xNN.
	iw := "BSS aa:aa:aa:aa:aa:01(on wlan0)\n\tsignal: -40.00 dBm\n\tSSID: \\x20Home\\x20\n" +
		"BSS aa:aa:aa:aa:aa:02(on wlan0)\n\tsignal: -50.00 dBm\n\tSSID: My Home\n"

	got = parseIWScan(iw)
	if len(got) != 2 || got[0].SSID != " Home " || got[1].SSID != "My Home" {
		t.Fatalf("iw scan = %+v", got)
	}
}

// A hidden network that keeps its name's length but sends zero bytes (hostapd's
// ignore_broadcast_ssid=2, a mesh system's backhaul) is no row of the list: as the strongest
// it was the one the setup page picked, nameless, and Connect was refused.
func TestScanParsersDropZeroFilledHiddenNetworks(t *testing.T) {
	t.Parallel()

	wpa := "bssid / frequency / signal level / flags / ssid\n" +
		"aa:aa:aa:aa:aa:01\t5180\t-30\t[WPA2-PSK-CCMP][ESS]\t\\x00\\x00\\x00\\x00\\x00\\x00\\x00\\x00\n" +
		"aa:aa:aa:aa:aa:02\t2412\t-50\t[WPA2-PSK-CCMP][ESS]\tHome\n"

	got := parseScanResults(wpa)
	if len(got) != 1 || got[0].SSID != "Home" {
		t.Fatalf("wpa_cli scan = %#v", got)
	}

	iw := "BSS aa:aa:aa:aa:aa:01(on wlan0)\n\tsignal: -30.00 dBm\n" +
		"\tSSID: \\x00\\x00\\x00\\x00\\x00\\x00\\x00\\x00\n\tRSN:\n" +
		"BSS aa:aa:aa:aa:aa:02(on wlan0)\n\tsignal: -50.00 dBm\n\tSSID: Home\n\tRSN:\n"

	got = parseIWScan(iw)
	if len(got) != 1 || got[0].SSID != "Home" {
		t.Fatalf("iw scan = %#v", got)
	}

	for _, ssid := range []string{"\x00\x00\x00", "Home\nNet", "Tab\there"} {
		if CheckWifi(ssid, "none", "") == nil {
			t.Fatalf("%q: the setup could join a name the list leaves out", ssid)
		}
	}
}

// The panel and the API name the network the Wi-Fi manager really hosts.
func TestSetupSSIDIsWhatTheSetupAPHosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "default-name")
	t.Setenv("SOUNDTAP_SETUP_NAME", path)

	if got := SetupSSID(); got != "SoundTap-Setup" {
		t.Errorf("before a name is published: %q", got)
	}

	for _, test := range []struct{ name, want string }{
		{"SoundTap ST20 A1B2C3\n", "SoundTap ST20 A1B2C3"},
		{strings.Repeat("x", 33) + "\n", "SoundTap-Setup"},
		{"\n", "SoundTap-Setup"},
	} {
		err := os.WriteFile(path, []byte(test.name), 0o600)
		if err != nil {
			t.Fatal(err)
		}

		if got := SetupSSID(); got != test.want {
			t.Errorf("%q gave %q, want %q", test.name, got, test.want)
		}
	}
}

// errDiskFull is the persistence failure a test injects.
var errDiskFull = errors.New("disk full")
