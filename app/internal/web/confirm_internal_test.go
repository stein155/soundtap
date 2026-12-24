// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stein155/soundtap/app/internal/wifi"
)

// Dangerous routes need a press on the speaker; the rest, peer routes included, do not.
func TestNeedsPress(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		method, target string
		want           bool
	}{
		{"POST", "/api/factory-reset", true},
		{"POST", "/api/reboot", true},
		{"POST", "/api/wifi", true},
		{"POST", "/api/bluetooth/clear", true},
		{"POST", "/api/bluetooth/forget", true},
		{"POST", "/api/trial/back", true},
		{"POST", "/api/trial", false},
		{"POST", "/api/trial/sound", false},
		{"POST", "/api/bluetooth/pair", false},
		{"POST", "/api/restore", true},
		{"POST", "/api/setup", true},
		{"POST", "/api/firmware?install=1", true},
		{"POST", "/api/core-update", false}, // a fetched, signed release: no press (ADR 0048)
		{"POST", "/api/firmware", false},
		{"POST", "/api/soundtapd", false}, // gone: the app comes only with a SoundTap release
		{"GET", "/api/debug", true},
		{"POST", "/api/pair", true},
		{"DELETE", "/api/pair/0a1b2c3d", true},
		{"GET", "/api/pair", false},
		{"POST", "/api/wifi/scan", false},
		{"POST", "/api/volume", false},
		{"POST", "/api/multiroom/follow", false},
		{"GET", "/api/info", false},
	} {
		got := needsPress(httptest.NewRequestWithContext(context.Background(), testCase.method, testCase.target, nil))
		if got != testCase.want {
			t.Errorf("%s %s: needsPress = %v, want %v", testCase.method, testCase.target, got, testCase.want)
		}
	}
}

func TestOnDeviceRefusesWithoutPress(t *testing.T) {
	t.Parallel()

	srv := testServer()

	var gotToken string

	srv.ReconfigureForTest(func(o *Options) {
		o.Panel.Confirm = func(_ context.Context, _, token string) error {
			gotToken = token

			return ErrNotConfirmed
		}
	})

	ran := false
	handler := srv.onDevice(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	r := httptest.NewRequestWithContext(context.Background(), "POST", "/api/reboot", nil)
	r.Header.Set(DeviceTokenHeader, "abc")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, r)

	if ran || rec.Code != http.StatusForbidden {
		t.Fatalf("ran=%v code=%d, want a 403 and no handler", ran, rec.Code)
	}

	if gotToken != "abc" {
		t.Fatalf("token = %q, want the header's", gotToken)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), "POST", "/api/volume", nil))

	if !ran {
		t.Fatal("an ordinary write waited for a press")
	}
}

// The UI says why a request held for a press failed in its own language, so each way it
// fails carries its own code.
func TestPressRefusalsCarryTheirCode(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		err    error
		status int
		code   string
	}{
		{ErrNotConfirmed, http.StatusForbidden, "not_confirmed"},
		{ErrConfirmSuperseded, http.StatusConflict, "confirm_superseded"},
		{context.Canceled, http.StatusRequestTimeout, "timeout"},
	} {
		srv := testServer()
		srv.ReconfigureForTest(func(o *Options) {
			o.Panel.Confirm = func(context.Context, string, string) error { return testCase.err }
		})

		rec := httptest.NewRecorder()
		srv.onDevice(http.NotFoundHandler()).ServeHTTP(
			rec,
			httptest.NewRequestWithContext(context.Background(), "POST", "/api/reboot", nil),
		)

		var body struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}

		err := json.Unmarshal(rec.Body.Bytes(), &body)
		if err != nil {
			t.Fatal(err)
		}

		if rec.Code != testCase.status || body.Code != testCase.code || body.Error == "" {
			t.Errorf(
				"%v: %d %+v, want %d with code %s and a message",
				testCase.err,
				rec.Code,
				body,
				testCase.status,
				testCase.code,
			)
		}
	}
}

// ADR 0048: every install upload waits for the press, one with a .sig included: a release's
// .sig can be replayed with another body, and the install writes the fallback slot before it
// compares the digest.
func TestASignedUploadWaitsForThePress(t *testing.T) {
	t.Parallel()

	srv := testServer()
	asked := 0

	srv.ReconfigureForTest(func(o *Options) {
		o.Panel.Confirm = func(context.Context, string, string) error {
			asked++

			return ErrNotConfirmed
		}
	})

	for _, testCase := range []struct{ method, target, sig string }{
		{"POST", "/api/firmware?install=1", "c2lnbmVk"},
		{"POST", "/api/firmware?install=1", ""},
	} {
		asked = 0
		ran := false
		handler := srv.onDevice(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))

		r := httptest.NewRequestWithContext(context.Background(), testCase.method, testCase.target, nil)
		if testCase.sig != "" {
			r.Header.Set("X-SoundTap-Signature", testCase.sig)
		}

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)

		if asked != 1 || ran || rec.Code != http.StatusForbidden {
			t.Errorf(
				"%s %s sig %q: asked %d, ran %v, code %d; want the press asked and a 403",
				testCase.method,
				testCase.target,
				testCase.sig,
				asked,
				ran,
				rec.Code,
			)
		}
	}
}

// A phone on the setup AP joins the speaker to a Wi-Fi network without the hold while the AP
// is up for setup (no network saved, or someone asked for it) and is the speaker's only link.
// Everything else keeps the hold: the same join from the home network, another press route
// from the AP, the AP that only waits for the saved network's retry, an AP that is down, a
// speaker also on the LAN by cable, and a setup subnet that another interface also holds.
func TestSetupAPWifiJoinNeedsNoHold(t *testing.T) {
	t.Parallel()

	const (
		apLocal  = "192.168.42.1:80"
		apPhone  = "192.168.42.23:51000"
		lanLocal = "192.168.1.30:80"
		lanHost  = "192.168.1.40:51000"
		apLocal6 = "[::ffff:192.168.42.1]:80"
		apPhone6 = "[::ffff:192.168.42.23]:51000"
		apSelf   = "192.168.42.1:51000"
	)

	apUp := map[string][]net.Addr{
		"lo":    {ipNet(t, "127.0.0.1/8")},
		"wlan0": {ipNet(t, "fe80::1/64")},
		"wlan1": {ipNet(t, "192.168.42.1/24"), ipNet(t, "fe80::2/64")},
		"eth0":  {ipNet(t, "fe80::3/64")}, // a cable without a lease
	}
	cabled := map[string][]net.Addr{
		"wlan1": {ipNet(t, "192.168.42.1/24")},
		"eth0":  {ipNet(t, "192.168.1.30/24")},
	}
	cabledV6 := map[string][]net.Addr{
		"wlan1": {ipNet(t, "192.168.42.1/24")},
		"eth0":  {ipNet(t, "2001:db8::30/64")},
	}
	clash := map[string][]net.Addr{
		"wlan1": {ipNet(t, "192.168.42.1/24")},
		"usb0":  {ipNet(t, "192.168.42.7/24")},
	}
	apGone := map[string][]net.Addr{"wlan0": {ipNet(t, "192.168.1.30/24")}}
	stationToo := map[string][]net.Addr{
		"wlan0": {ipNet(t, "192.168.1.30/24")},
		"wlan1": {ipNet(t, "192.168.42.1/24")},
	}

	const noMarker, setup = "-", wifi.SetupAPForSetup

	for _, testCase := range []struct {
		name, method, path, local, remote, marker string
		addrs                                     map[string][]net.Addr
		wantHold                                  bool
	}{
		{"setup AP join", "POST", "/api/wifi", apLocal, apPhone, setup, apUp, false},
		{"home network join", "POST", "/api/wifi", lanLocal, lanHost, setup, cabled, true},
		{"setup AP join beside a cable", "POST", "/api/wifi", apLocal, apPhone, setup, cabled, true},
		{"setup AP join beside an IPv6 cable", "POST", "/api/wifi", apLocal, apPhone, setup, cabledV6, true},
		{"setup AP reset", "POST", "/api/factory-reset", apLocal, apPhone, setup, apUp, true},
		{"setup AP reboot", "POST", "/api/reboot", apLocal, apPhone, setup, apUp, true},
		{"setup AP pairing", "POST", "/api/pair", apLocal, apPhone, setup, apUp, true},
		{"retry AP join", "POST", "/api/wifi", apLocal, apPhone, "", apUp, true},
		{"AP marker gone", "POST", "/api/wifi", apLocal, apPhone, noMarker, apUp, true},
		{"AP address gone", "POST", "/api/wifi", apLocal, apPhone, setup, apGone, true},
		{"home host routed to the AP address", "POST", "/api/wifi", apLocal, lanHost, setup, apUp, true},
		{"setup subnet also on the LAN", "POST", "/api/wifi", apLocal, apPhone, setup, clash, true},
		{"setup AP join, IPv4-mapped", "POST", "/api/wifi", apLocal6, apPhone6, setup, apUp, false},
		{"the speaker calling its AP address", "POST", "/api/wifi", apLocal, apSelf, setup, apUp, true},
		{"setup AP join beside a joined station", "POST", "/api/wifi", apLocal, apPhone, setup, stationToo, true},
		{"interfaces unreadable", "POST", "/api/wifi", apLocal, apPhone, setup, nil, true},
		{"marker not exactly setup", "POST", "/api/wifi", apLocal, apPhone, setup + "\n", apUp, true},
	} {
		srv := testServer()
		srv.sysRoot, srv.log = t.TempDir(), slog.New(slog.DiscardHandler)
		addrs := testCase.addrs
		srv.ifaceAddrs = func() (map[string][]net.Addr, error) {
			if addrs == nil {
				return nil, errors.New("no interfaces") //nolint:err113 // a one-off for this fake
			}

			return addrs, nil
		}

		if testCase.marker != noMarker {
			marker := sysPath(srv.sysRoot, setupAPMarkerFile)

			err := os.MkdirAll(filepath.Dir(marker), 0o755)
			if err == nil {
				err = os.WriteFile(marker, []byte(testCase.marker), 0o644)
			}

			if err != nil {
				t.Fatal(err)
			}
		}

		asked := 0

		srv.ReconfigureForTest(func(o *Options) {
			o.Panel.Confirm = func(context.Context, string, string) error {
				asked++

				return ErrNotConfirmed
			}
		})

		ran := false
		handler := srv.onDevice(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))

		local, err := net.ResolveTCPAddr("tcp", testCase.local)
		if err != nil {
			t.Fatal(err)
		}

		ctx := context.WithValue(context.Background(), http.LocalAddrContextKey, local)
		r := httptest.NewRequestWithContext(ctx, testCase.method, testCase.path, nil)
		r.RemoteAddr = testCase.remote

		handler.ServeHTTP(httptest.NewRecorder(), r)

		if held := asked == 1 && !ran; held != testCase.wantHold || held == ran {
			t.Errorf("%s: asked %d, ran %v; want hold %v", testCase.name, asked, ran, testCase.wantHold)
		}
	}
}

// A cabled ST20 or ST300 is on the LAN while its cable has a link, before its lease or while
// its router restarts too: a phone on its setup AP still needs the hold then.
func TestSetupAPWifiJoinHeldWhileTheCableHasALink(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		carrier  string
		wantHold bool
	}{{"1\n", true}, {"0\n", false}} {
		srv := testServer()
		srv.sysRoot, srv.log = t.TempDir(), slog.New(slog.DiscardHandler)
		srv.ifaceAddrs = func() (map[string][]net.Addr, error) {
			return map[string][]net.Addr{"wlan1": {ipNet(t, "192.168.42.1/24")}}, nil
		}

		for path, body := range map[string]string{
			setupAPMarkerFile: wifi.SetupAPForSetup,
			eth0CarrierFile:   testCase.carrier,
		} {
			file := sysPath(srv.sysRoot, path)

			err := os.MkdirAll(filepath.Dir(file), 0o755)
			if err == nil {
				err = os.WriteFile(file, []byte(body), 0o644)
			}

			if err != nil {
				t.Fatal(err)
			}
		}

		local, err := net.ResolveTCPAddr("tcp", "192.168.42.1:80")
		if err != nil {
			t.Fatal(err)
		}

		ctx := context.WithValue(context.Background(), http.LocalAddrContextKey, local)
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, wifiPath, nil)
		r.RemoteAddr = "192.168.42.23:51000"

		if got := !srv.setupAPJoin(r); got != testCase.wantHold {
			t.Errorf("carrier %q: hold %v, want %v", testCase.carrier, got, testCase.wantHold)
		}
	}
}

func ipNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()

	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}

	ipnet.IP = ip

	return ipnet
}
