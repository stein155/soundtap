// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package snapcontrol

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
)

func standIn(t *testing.T) *Server {
	t.Helper()

	rows := func(context.Context) ([]multiroom.Client, error) {
		return []multiroom.Client{
			{
				ID: "soundtap-zolder", Kind: multiroom.KindSoundTap, Name: "Zolder", Host: "soundtap",
				IP: "192.0.2.10", Percent: 30, GroupID: "g1", Current: true, Member: true, Connected: true,
			},
			{
				ID: "phone-uuid", Kind: multiroom.KindSnapcast, Name: "Telefoon", Host: "Telefoon",
				IP: "192.0.2.40", Percent: 35, Muted: true, GroupID: "g2", Connected: true,
			},
			{
				ID: "00:11:22:33:44:55", Kind: multiroom.KindSnapcast, Name: "werkkamer", Host: "werkkamer",
				IP: "192.0.2.41", Percent: 50, GroupID: "g1", Member: true, Connected: false, LastSeenAgo: 90,
			},
		}, nil
	}

	srv := New(rows, slog.New(slog.DiscardHandler))

	err := srv.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(srv.Stop)

	return srv
}

type line struct {
	conn net.Conn
	in   *bufio.Reader
}

func dial(t *testing.T, srv *Server) *line {
	t.Helper()

	var dialer net.Dialer

	conn, err := dialer.DialContext(t.Context(), "tcp4", srv.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	return &line{conn: conn, in: bufio.NewReader(conn)}
}

// send writes raw as the app does, and reads one reply line.
func (l *line) ask(t *testing.T, raw string) map[string]any {
	t.Helper()

	_, err := l.conn.Write([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}

	_ = l.conn.SetReadDeadline(time.Now().Add(2 * time.Second))

	text, err := l.in.ReadString('\n')
	if err != nil {
		t.Fatalf("no reply to %q: %v", raw, err)
	}

	var out map[string]any

	err = json.Unmarshal([]byte(text), &out)
	if err != nil {
		t.Fatalf("reply %q: %v", text, err)
	}

	return out
}

// closed reports whether the server hung up on l: an end of stream, or a reset when it
// closed with bytes of l's still unread. A timeout means it is still open.
func (l *line) closed() bool {
	_ = l.conn.SetReadDeadline(time.Now().Add(2 * time.Second))

	_, err := l.in.ReadByte()

	var timeout net.Error

	return errors.Is(err, io.EOF) || (err != nil && (!errors.As(err, &timeout) || !timeout.Timeout()))
}

// The Android app's own sequence: on connect Server.GetStatus with id 0, written as
// println(message + "\r\n"), so an empty line follows; the refresh button asks again with
// the next id; a volume change is refused but answered in a form the app can read.
func TestTheAndroidAppGetsItsStatus(t *testing.T) {
	t.Parallel()

	app := dial(t, standIn(t))

	got := app.ask(t, `{"id":0,"jsonrpc":"2.0","method":"Server.GetStatus"}`+"\r\n\n")
	if got["id"] != 0.0 || got["error"] != nil {
		t.Fatalf("reply = %v", got)
	}

	raw, err := json.Marshal(got["result"])
	if err != nil {
		t.Fatal(err)
	}

	var result struct {
		Server snapStatus `json:"server"`
	}

	err = json.Unmarshal(raw, &result)
	if err != nil {
		t.Fatal(err)
	}

	status := result.Server
	if len(status.Groups) != 2 || len(status.Groups[0].Clients) != 2 || len(status.Groups[1].Clients) != 1 {
		t.Fatalf("groups = %+v", status.Groups)
	}

	for _, group := range status.Groups {
		if group.StreamID != streamID {
			t.Errorf("group %s plays %q", group.ID, group.StreamID)
		}

		for _, client := range group.Clients {
			if client.Host.MAC != "" || client.Host.OS != "" || client.Host.Arch != "" {
				t.Errorf("client %s shows %+v: more than GET /api/multiroom gives", client.ID, client.Host)
			}
		}
	}

	phone := status.Groups[1].Clients[0]
	if phone.ID != "phone-uuid" || phone.Host.Name != "Telefoon" || !phone.Config.Volume.Muted ||
		phone.Config.Volume.Percent != 35 || phone.Snapclient.ProtocolVersion != streamProtocol {
		t.Errorf("phone = %+v", phone)
	}

	if gone := status.Groups[0].Clients[1]; gone.Connected || time.Now().Unix()-gone.LastSeen.Sec < 90 {
		t.Errorf("an offline client = %+v", gone)
	}

	if len(status.Streams) != 1 || status.Streams[0].URI.Query["name"] == "" {
		t.Errorf("streams = %+v: the app fails on an empty query", status.Streams)
	}

	again := app.ask(t, `{"id":1,"jsonrpc":"2.0","method":"Server.GetStatus"}`+"\r\n\n")
	if again["id"] != 1.0 || again["result"] == nil {
		t.Fatalf("refresh = %v", again)
	}

	set := app.ask(t, `{"id":2,"jsonrpc":"2.0","method":"Client.SetVolume","params":{"id":"phone-uuid",`+
		`"volume":{"muted":false,"percent":100}}}`+"\r\n\n")

	failed, _ := set["error"].(map[string]any)
	if set["id"] != 2.0 || failed["code"] != float64(codeNoMethod) || failed["data"] == nil {
		t.Fatalf("a write = %v, want method not found with data", set)
	}
}

// Only the two read methods are answered; everything else is refused before it could
// reach snapserver.
func TestOnlyReadsAreAnswered(t *testing.T) {
	t.Parallel()

	app := dial(t, standIn(t))

	cases := []struct {
		raw  string
		id   any
		code int
	}{
		{`{"id":"v","jsonrpc":"2.0","method":"Server.GetRPCVersion"}`, "v", 0},
		{`{"id":3,"jsonrpc":"2.0","method":"Server.DeleteClient","params":{"id":"phone-uuid"}}`, 3.0, codeNoMethod},
		{`{"id":4,"jsonrpc":"2.0","method":"Group.SetClients","params":{"clients":[],"id":"g1"}}`, 4.0, codeNoMethod},
		{`[{"id":5,"jsonrpc":"2.0","method":"Server.GetStatus"}]`, nil, codeRequest},
		{`{"id":6,`, nil, codeParse},
		{`{"id":{"x":1},"jsonrpc":"2.0","method":"Server.GetStatus"}`, nil, codeRequest},
	}
	for _, test := range cases {
		got := app.ask(t, test.raw+"\n")

		failed, _ := got["error"].(map[string]any)
		code := 0

		if failed != nil {
			code = int(failed["code"].(float64))
		}

		if got["id"] != test.id || code != test.code {
			t.Errorf("%s = %v, want id %v and code %d", test.raw, got, test.id, test.code)
		}
	}
	// A notification gets no reply: the next reply is the next request's.
	got := app.ask(t, `{"jsonrpc":"2.0","method":"Server.GetStatus"}`+"\n"+
		`{"id":7,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}`+"\n")
	if got["id"] != 7.0 {
		t.Errorf("after a notification = %v", got)
	}
}

func TestALineTooLongHangsUp(t *testing.T) {
	t.Parallel()

	app := dial(t, standIn(t))
	_, _ = app.conn.Write([]byte(`{"id":1,"method":"` + strings.Repeat("x", maxLine) + "\"}\n"))

	if !app.closed() {
		t.Error("a line over the limit was kept")
	}
}

func TestTooManyRequestsHangUp(t *testing.T) {
	t.Parallel()

	app := dial(t, standIn(t))
	for range maxRequests {
		app.ask(t, `{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}`+"\n")
	}

	_, _ = app.conn.Write([]byte(`{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}` + "\n"))

	if !app.closed() {
		t.Errorf("request %d within %s was answered", maxRequests+1, rateWindow)
	}
}

// One host holds at most maxPerHost connections, so it cannot take every slot from the
// owner's app; all hosts together at most maxConns.
func TestConnectionsPerHostAndInAll(t *testing.T) {
	t.Parallel()

	srv := standIn(t)
	srv.mu.Lock()
	srv.hostOf = func(addr net.Addr) string { return addr.String() } // every test connection its own host
	srv.mu.Unlock()

	for range maxConns {
		dial(t, srv).ask(t, `{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}`+"\n")
	}

	if !dial(t, srv).closed() {
		t.Errorf("connection %d was kept", maxConns+1)
	}

	one := standIn(t)
	for range maxPerHost {
		dial(t, one).ask(t, `{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}`+"\n")
	}

	if !dial(t, one).closed() {
		t.Errorf("connection %d from one host was kept", maxPerHost+1)
	}
}

// The request budget belongs to the host: hanging up and dialling again does not renew it,
// and empty lines count too, so they cannot hold a connection open past its idle timeout.
func TestTheBudgetOutlivesAConnection(t *testing.T) {
	t.Parallel()

	srv := standIn(t)
	first := dial(t, srv)

	for range maxRequests / 2 {
		first.ask(t, "\n"+`{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}`+"\n")
	}

	_ = first.conn.Close()

	again := dial(t, srv)
	_, _ = again.conn.Write([]byte(`{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}` + "\n"))

	if !again.closed() {
		t.Error("a new connection got a new budget")
	}
}

// When the speaker stops leading, the port closes and so does every open connection.
func TestStopHangsUpAndStopsListening(t *testing.T) {
	t.Parallel()

	srv := standIn(t)
	addr := srv.Addr().String()
	app := dial(t, srv)
	app.ask(t, `{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}`+"\n")

	srv.Stop()

	if !app.closed() {
		t.Error("an open connection stayed after Stop")
	}

	if srv.Listening() {
		t.Error("still listening after Stop")
	}

	dialer := net.Dialer{Timeout: time.Second}

	conn, err := dialer.DialContext(t.Context(), "tcp4", addr)
	if err == nil {
		_ = conn.Close()

		t.Error("the port still takes connections after Stop")
	}
}

// flakyListener fails its first Accept as a listener out of file descriptors does.
type flakyListener struct {
	net.Listener

	failed bool
}

func (f *flakyListener) Accept() (net.Conn, error) {
	if !f.failed {
		f.failed = true

		return nil, syscall.EMFILE
	}

	conn, err := f.Listener.Accept()
	if err != nil {
		return nil, fmt.Errorf("accept: %w", err)
	}

	return conn, nil
}

// A failed Accept other than Stop's close is waited out: the stand-in still answers after
// it, and Stop still ends it.
func TestAcceptOutlivesAFailedAccept(t *testing.T) {
	t.Parallel()

	srv := standIn(t)
	srv.Stop()

	inner, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	flaky := &flakyListener{Listener: inner}

	srv.mu.Lock()
	srv.ln = flaky
	srv.mu.Unlock()

	done := make(chan struct{})

	go func() {
		srv.accept(flaky)
		close(done)
	}()

	reply := dial(t, srv).ask(t, `{"id":1,"jsonrpc":"2.0","method":"Server.GetRPCVersion"}`+"\n")
	if reply["result"] == nil {
		t.Fatalf("reply %v after a failed accept, want the version", reply)
	}

	srv.Stop()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("accept still running after Stop")
	}
}
