// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wpactrl_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/wpactrl"
	"github.com/stein155/soundtap/app/internal/wpactrl/wpactrltest"
)

func dial(t *testing.T, handle func(string) string) (*wpactrl.Conn, *wpactrltest.Server, string) {
	t.Helper()
	dir := wpactrltest.ShortDir(t)
	srv := wpactrltest.Listen(t, dir, "wlan0", handle)

	conn, err := wpactrl.Dial(srv.Path, dir)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { conn.Close() })

	return conn, srv, dir
}

func TestRequestsGetTheirReplies(t *testing.T) {
	t.Parallel()

	ids := 0
	conn, srv, _ := dial(t, func(cmd string) string {
		switch {
		case cmd == "STATUS":
			return "bssid=aa:bb:cc:dd:ee:ff\nssid= my net \nid=1\nmode=station\nwpa_state=COMPLETED\n"
		case cmd == "ADD_NETWORK":
			ids++

			return string(rune('0'+ids-1)) + "\n"
		case strings.HasPrefix(cmd, "SET_NETWORK 0 ssid "), cmd == "ENABLE_NETWORK 0",
			cmd == "REMOVE_NETWORK all", cmd == "REMOVE_NETWORK 0":
			return "OK\n"
		case strings.HasPrefix(cmd, "SET_NETWORK"):
			return "FAIL\n"
		case cmd == "SCAN_RESULTS":
			return "bssid / frequency / signal level / flags / ssid\n" +
				"aa:bb:cc:dd:ee:01\t2437\t-50\t[WPA2-PSK-CCMP][ESS]\thome net \n" +
				"aa:bb:cc:dd:ee:02\t2412\tx\t[ESS]\tbroken\n"
		}

		return ""
	})
	ctx := context.Background()

	st, err := conn.Status(ctx)
	if err != nil || st["ssid"] != " my net " || st["wpa_state"] != "COMPLETED" || st["id"] != "1" {
		t.Fatalf("status = %q, %v", st, err)
	}

	id, err := conn.AddNetwork(ctx)
	if err != nil || id != 0 {
		t.Fatalf("add = %d, %v", id, err)
	}

	err = conn.SetNetwork(ctx, 0, "ssid", "686f6d65")
	if err != nil {
		t.Fatal(err)
	}

	err = conn.SetNetwork(ctx, 0, "psk", "secret-key-value")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("a refused SET_NETWORK = %v; want an error without the value", err)
	}

	if !wpactrl.Refused(err) {
		t.Fatalf("FAIL is not read as a refusal: %v", err)
	}

	for _, call := range []func(context.Context) error{
		func(ctx context.Context) error { return conn.EnableNetwork(ctx, 0) },
		func(ctx context.Context) error { return conn.RemoveNetwork(ctx, 0) },
		conn.RemoveAllNetworks,
	} {
		err = call(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}

	bss, err := conn.ScanResults(ctx)
	if err != nil || len(bss) != 1 || bss[0].SSID != "home net " || bss[0].Signal != -50 || bss[0].Freq != 2437 {
		t.Fatalf("scan results = %+v, %v", bss, err)
	}

	if !conn.Ping(ctx) {
		t.Fatal("no PONG")
	}

	if !srv.Has("REMOVE_NETWORK all") {
		t.Fatal("server missed a command")
	}
}

func TestEventsArriveAfterAttach(t *testing.T) {
	t.Parallel()

	conn, srv, _ := dial(t, nil)

	ctx := context.Background()

	err := conn.Attach(ctx)
	if err != nil {
		t.Fatal(err)
	}

	srv.Event(`CTRL-EVENT-SSID-TEMP-DISABLED id=0 ssid="home" auth_failures=1 duration=10 reason=WRONG_KEY`)
	srv.Event("CTRL-EVENT-CONNECTED - Connection to aa:bb:cc:dd:ee:ff completed [id=2 id_str=]")

	var got []wpactrl.Event
	for len(got) < 2 {
		select {
		case ev := <-conn.Events():
			got = append(got, ev)
		case <-time.After(2 * time.Second):
			t.Fatalf("events = %+v", got)
		}
	}

	if got[0].Name != "CTRL-EVENT-SSID-TEMP-DISABLED" || got[0].Level != 3 {
		t.Fatalf("first event = %+v", got[0])
	}

	if r, _ := got[0].Field("reason"); r != "WRONG_KEY" {
		t.Fatalf("reason = %q", r)
	}

	if s, _ := got[0].Field("ssid"); s != "home" {
		t.Fatalf("ssid = %q", s)
	}

	if id, ok := got[1].Field("id"); !ok || id != "2" {
		t.Fatalf("id = %q, %v", id, ok)
	}
	// A request still gets its reply while events flow.
	if !conn.Ping(ctx) {
		t.Fatal("no PONG after events")
	}
}

func TestParseEventRejectsReplies(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"OK\n", "FAIL", "<x>nope", "bssid / frequency"} {
		if _, ok := wpactrl.ParseEvent(s); ok {
			t.Errorf("%q read as an event", s)
		}
	}
}

func TestAGoneSupplicantTimesOutAndCloseCleansUp(t *testing.T) {
	t.Parallel()

	conn, srv, dir := dial(t, nil)
	srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	if conn.Ping(ctx) {
		t.Fatal("a closed server answered")
	}

	conn.Close()

	_, err := conn.Request(context.Background(), "PING")
	if !errors.Is(err, wpactrl.ErrClosed) {
		t.Fatalf("request after close = %v", err)
	}

	if wpactrl.Refused(err) || wpactrl.Refused(nil) {
		t.Fatal("a closed connection or no error read as a refusal")
	}

	left, _ := filepath.Glob(filepath.Join(dir, "wpa_ctrl_*"))
	if len(left) != 0 {
		t.Fatalf("client sockets left behind: %v", left)
	}
}

func TestDialWithoutSupplicantFails(t *testing.T) {
	t.Parallel()

	dir := wpactrltest.ShortDir(t)

	_, err := wpactrl.Dial(filepath.Join(dir, "wlan0"), dir)
	if err == nil {
		t.Fatal("dial to nothing succeeded")
	}

	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("a failed dial left %v", left)
	}
}

func TestMultiLineCommandIsRefused(t *testing.T) {
	t.Parallel()

	conn, _, _ := dial(t, nil)

	_, err := conn.Request(context.Background(), "SET_NETWORK 0 ssid x\nREMOVE_NETWORK all")
	if err == nil {
		t.Fatal("a command with a newline went out")
	}
}

// A reply that comes after its request gave up is not taken as the next request's answer.
func TestALateReplyIsNotTheNextOnes(t *testing.T) {
	t.Parallel()

	conn, _, _ := dial(t, func(cmd string) string {
		if cmd == "STATUS" {
			time.Sleep(300 * time.Millisecond) // slow, as during a scan

			return "wpa_state=COMPLETED\n"
		}

		return ""
	})

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	_, err := conn.Status(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("STATUS err = %v, want a timeout", err)
	}

	pctx, pcancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer pcancel()

	if !conn.Ping(pctx) {
		t.Fatal("PING took STATUS's late reply for its own")
	}
}

func TestNetworkIDsReadsEachSSIDBack(t *testing.T) {
	t.Parallel()

	conn, _, _ := dial(t, func(cmd string) string {
		switch cmd {
		case "LIST_NETWORKS":
			return "network id / ssid / bssid / flags\n" +
				"0\thome\tany\t[CURRENT]\n1\tlab\tany\t\n2\t\\xff\tany\t\n3\thome\tany\t\n"
		case "GET_NETWORK 0 ssid", "GET_NETWORK 3 ssid":
			return "\"home\"\n"
		case "GET_NETWORK 1 ssid":
			return "\"lab\"\n"
		case "GET_NETWORK 2 ssid":
			return "ff\n"
		}

		return ""
	})

	for _, test := range []struct {
		ssid string
		want []int
	}{{"home", []int{0, 3}}, {"lab", []int{1}}, {"\xff", []int{2}}, {"gone", nil}} {
		ids, err := conn.NetworkIDs(context.Background(), []byte(test.ssid))
		if err != nil || !slices.Equal(ids, test.want) {
			t.Fatalf("NetworkIDs(%q) = %v, %v; want %v", test.ssid, ids, err, test.want)
		}
	}
}

// SCAN_RESULTS prints an SSID with wpa_supplicant's printf_encode; ParseScanResults gives back
// the name's own bytes, so it compares equal to the SSID a network was saved with.
func TestParseScanResultsUndoesTheSSIDEscapes(t *testing.T) {
	t.Parallel()

	for _, row := range []struct{ printed, want string }{
		{`Stein\xe2\x80\x99s iPhone`, "Stein’s iPhone"},
		{`Say \"hi\"`, `Say "hi"`},
		{`back\\slash`, `back\slash`},
		{`a\tb\nc\rd\ee`, "a\tb\nc\rd\x1be"},
		{`\xc3\xa9\xC3\xA9`, "éé"},
		{`plain name`, "plain name"},
		// Not what wpa_supplicant prints: kept as it is rather than guessed at.
		{`odd\q`, `odd\q`},
		{`cut\x4`, `cut\x4`},
		{`end\`, `end\`},
	} {
		out := "bssid / frequency / signal level / flags / ssid\n" +
			"aa:bb:cc:dd:ee:01\t2437\t-50\t[ESS]\t" + row.printed + "\n"

		bss := wpactrl.ParseScanResults(out)
		if len(bss) != 1 || bss[0].SSID != row.want {
			t.Errorf("%s: SSID = %+v, want %q", row.printed, bss, row.want)
		}
	}
}

// STATUS prints the joined network's name escaped as SCAN_RESULTS does. Read as it was, the
// network the speaker is on never matched its saved record, so the settings page did not
// keep it from being forgotten, and forgetting it cut the speaker off its Wi-Fi.
func TestStatusUndoesTheSSIDEscapes(t *testing.T) {
	t.Parallel()

	conn, _, _ := dial(t, func(cmd string) string {
		if cmd == "STATUS" {
			return "ssid=Stein\\xe2\\x80\\x99s \\\"iPhone\\\"\nwpa_state=COMPLETED\n"
		}

		return ""
	})

	st, err := conn.Status(t.Context())
	if err != nil || st["ssid"] != "Stein’s \"iPhone\"" {
		t.Fatalf("status = %q, %v", st, err)
	}
}
