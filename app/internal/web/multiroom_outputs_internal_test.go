// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/outputs"
	"github.com/stein155/soundtap/app/internal/snapcast"
)

const airplayRow = "airplay-aabbccddeeff"

// fakeOutputs is one AirPlay speaker, and what was asked of it.
type fakeOutputs struct {
	row    multiroom.Client
	err    error
	finds  int
	calls  []string
	closed bool
	// btAddr is a paired Bluetooth output's address; btErr what a Bluetooth search answers.
	btAddr string
	btErr  error
	// loadErr is what opening its file found.
	loadErr error
}

func (f *fakeOutputs) LoadErr() error { return f.loadErr }

func (f *fakeOutputs) Close() error {
	f.closed = true

	return nil
}

func (f *fakeOutputs) Rows() []multiroom.Client { return []multiroom.Client{f.row} }
func (f *fakeOutputs) Has(id string) bool       { return id == f.row.ID }
func (f *fakeOutputs) Active() bool             { return f.row.Member }
func (f *fakeOutputs) Find()                    { f.finds++ }

func (f *fakeOutputs) FindBluetooth() error {
	f.calls = append(f.calls, "btfind")

	return f.btErr
}

func (f *fakeOutputs) IsBluetooth(addr string) bool { return addr == f.btAddr }

func (f *fakeOutputs) SetMember(_ string, member bool) error {
	f.calls = append(f.calls, "member")

	if f.err == nil {
		f.row.Member = member
	}

	return f.err
}

func (f *fakeOutputs) SetVolume(_ context.Context, _ string, percent int, muted bool) error {
	f.calls = append(f.calls, "volume")
	f.row.Percent, f.row.Muted = percent, muted

	return f.err
}

func (f *fakeOutputs) SetDelay(_ string, delayMS int) error {
	f.calls = append(f.calls, "delay")

	if delayMS > outputs.MaxDelayMS {
		return outputs.ErrDelay
	}

	f.row.DelayMS = delayMS

	return f.err
}

func (f *fakeOutputs) Forget(string) error {
	f.calls = append(f.calls, "forget")

	return f.err
}

func outputsServer(fake *fakeMultiroom) (*Server, *fakeOutputs) {
	out := &fakeOutputs{row: multiroom.Client{
		ID: airplayRow, Kind: multiroom.KindAirPlay, Name: "Study", IP: "192.168.1.21",
		Percent: 20, Connected: true, State: outputs.StateIdle,
	}}
	srv := testServer()
	srv.log = slog.New(slog.DiscardHandler)
	srv.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = fake, "local" })
	srv.SetOutputs(out)

	return srv, out
}

// An outputs file that could not be read is named among the on-box stores, the list the
// support bundle prints and the self-test's store check reads, as the other stores of the
// owner's state are.
func TestUnreadableOutputsFileIsReported(t *testing.T) {
	t.Parallel()

	srv, out := outputsServer(&fakeMultiroom{})
	out.loadErr = fmt.Errorf("%w: permission denied", atomicjson.ErrUnreadable)

	var bundle strings.Builder

	srv.writeDebugStores(&bundle)

	if !strings.Contains(bundle.String(), "outputs    : "+out.loadErr.Error()) {
		t.Fatalf("support bundle stores:\n%s", bundle.String())
	}
}

// The support bundle lists each output with its kind, switch and state, as the Group page
// shows them, and without the name its owner gave it (headphones named after a person).
func TestSupportBundleListsTheOutputs(t *testing.T) {
	t.Parallel()

	srv, out := outputsServer(&fakeMultiroom{})
	out.row.Member, out.row.State = true, outputs.StateUnreachable

	var bundle strings.Builder

	srv.writeDebugOutputs(&bundle)

	text := bundle.String()
	if !strings.Contains(text, "output     : "+airplayRow+" airplay on=true state=unreachable") ||
		strings.Contains(text, "Study") {
		t.Fatalf("support bundle outputs:\n%s", text)
	}
}

// An output's id holds its MAC: the bundle masks it also when the MAC has only decimal
// digits, which the MAC pattern cannot tell from a number.
func TestSupportBundleMasksAnOutputsMAC(t *testing.T) {
	t.Parallel()

	srv, out := outputsServer(&fakeMultiroom{})
	out.row.ID = "bluetooth-001122334455"

	var bundle strings.Builder

	srv.writeDebugOutputs(&bundle)

	text := srv.newRedactor(t.Context()).scrub(bundle.String())
	if strings.Contains(text, "001122334455") {
		t.Fatalf("support bundle outputs:\n%s", text)
	}
}

// An output is a row of the list like any other device, and the calls on a row reach it by
// its id without a word to snapserver.
func TestOutputRowsAndCalls(t *testing.T) {
	t.Parallel()

	fake := &fakeMultiroom{statuses: []snapcast.Status{multiroomStatus()}}
	srv, out := outputsServer(fake)
	handler := srv.Handler()
	row := "/api/multiroom/clients/" + airplayRow

	for _, call := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPut, row + "/volume", `{"percent":35,"muted":false}`, http.StatusOK},
		{http.MethodPut, row + "/membership", `{"member":true}`, http.StatusOK},
		{http.MethodPut, row + "/delay", `{"delayMs":40}`, http.StatusOK},
		{http.MethodPut, row + "/delay", `{"delayMs":5000}`, http.StatusBadRequest},
		{http.MethodPut, row + "/delay", `{}`, http.StatusBadRequest},
		{http.MethodPut, "/api/multiroom/clients/peer/delay", `{"delayMs":40}`, http.StatusNotFound},
		{http.MethodPost, "/api/multiroom/find", "", http.StatusNoContent},
		{http.MethodDelete, row, "", http.StatusNoContent},
	} {
		rec := multiroomRequest(t, handler, call.method, call.path, call.body)
		if rec.Code != call.want {
			t.Errorf("%s %s %s = %d %s, want %d", call.method, call.path, call.body, rec.Code, rec.Body, call.want)
		}
	}

	if want := []string{"volume", "member", "delay", "delay", "forget"}; !slices.Equal(out.calls, want) {
		t.Fatalf("calls %v, want %v", out.calls, want)
	}

	if out.finds != 1 || fake.volumeID != "" || len(fake.deleted) != 0 {
		t.Fatalf("finds %d, snapserver volume %q, deleted %v", out.finds, fake.volumeID, fake.deleted)
	}

	var rows []multiroom.Client

	rec := multiroomRequest(t, handler, http.MethodGet, "/api/multiroom", "")

	err := json.Unmarshal(rec.Body.Bytes(), &rows)
	if err != nil || len(rows) == 0 {
		t.Fatalf("list %s: %v", rec.Body, err)
	}

	last := rows[len(rows)-1]
	if last.ID != airplayRow || last.Kind != multiroom.KindAirPlay || !last.Member || last.Percent != 35 ||
		last.DelayMS != 40 || last.State != outputs.StateIdle {
		t.Fatalf("output row %+v", last)
	}
}

// The outputs' refusals keep their own answers.
func TestOutputRefusals(t *testing.T) {
	t.Parallel()

	srv, out := outputsServer(&fakeMultiroom{statuses: []snapcast.Status{multiroomStatus()}})
	handler := srv.Handler()
	row := "/api/multiroom/clients/" + airplayRow

	out.err = outputs.ErrFull

	rec := multiroomRequest(t, handler, http.MethodPut, row+"/membership", `{"member":true}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("a fifth output = %d %s", rec.Code, rec.Body)
	}

	out.err = multiroom.ErrClientConnected

	rec = multiroomRequest(t, handler, http.MethodDelete, row, "")
	if rec.Code != http.StatusConflict {
		t.Errorf("forgetting an output that is there = %d %s", rec.Code, rec.Body)
	}
}

// A speaker that plays on an output is findable for Snapcast devices too, with nobody
// listening yet; and it knows its fellow speakers by address.
func TestOutputKeepsTheSpeakerAnnounced(t *testing.T) {
	t.Parallel()

	alone := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{
		{ID: "local", Connected: true},
	}}}}
	srv, out := outputsServer(&fakeMultiroom{statuses: []snapcast.Status{alone, alone}})
	mdns := &snapcastMDNS{}

	srv.AttachForTest(func(h *Attached) { h.Audio.MultiroomActive = func(bool) {} })
	srv.SetMDNS(mdns)

	multiroom.SyncListeners(context.Background(), srv.groupEnv())

	out.row.Member = true

	multiroom.SyncListeners(context.Background(), srv.groupEnv())

	if !slices.Equal(mdns.set, []bool{false, true}) {
		t.Fatalf("SetSnapcast %v, want off alone, then on with an output", mdns.set)
	}

	srv.SetDevice(Device{ID: "0242AC110007", Name: "Keuken", IP: "192.168.1.7", Port: 8080})

	if !srv.SpeakerAt(netip.MustParseAddr("192.168.1.7"), "") ||
		srv.SpeakerAt(netip.MustParseAddr("192.168.1.21"), "") {
		t.Fatal("SpeakerAt knows the speaker at .7 and nobody at .21")
	}
	// A speaker's AirPlay receiver is named after its device id, which holds at any of its
	// addresses: an ST20 on cable and Wi-Fi, or one that took a new lease.
	if !srv.SpeakerAt(netip.MustParseAddr("192.168.1.22"), "0242ac110007") ||
		srv.SpeakerAt(netip.MustParseAddr("192.168.1.22"), "0242AC110008") {
		t.Fatal("SpeakerAt knows the speaker 0242AC110007 by its id at any address, and no other id")
	}
	// One that said goodbye may have left its address to another device.
	srv.SetDevice(Device{ID: "0242AC110007", IP: "192.168.1.7", Departure: true})

	if srv.SpeakerAt(netip.MustParseAddr("192.168.1.7"), "0242AC110007") {
		t.Fatal("SpeakerAt counts a speaker that said goodbye")
	}
}

// Discovery never lists this speaker itself, so SpeakerAt has to know its own addresses: an
// AirPlay or Cast announcement at one of them is not an output, or any host on the network
// could have the speaker play into its own AirPlay receiver.
func TestSpeakerAtKnowsItself(t *testing.T) {
	t.Parallel()

	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}

	var own netip.Addr

	for _, addr := range addrs {
		prefix, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}

		if ip, ok := netip.AddrFromSlice(prefix.IP); ok && ip.Unmap().Is4() && !ip.IsLoopback() {
			own = ip.Unmap()

			break
		}
	}

	if !own.IsValid() {
		t.Skip("no IPv4 address but loopback")
	}

	if !new(Server).SpeakerAt(own, "") {
		t.Error("SpeakerAt does not know this speaker's own address")
	}
}

// A Bluetooth search starts from the Group page without a press, and a speaker without
// Bluetooth to send with says so.
func TestOutputBluetoothSearch(t *testing.T) {
	t.Parallel()

	srv, out := outputsServer(&fakeMultiroom{statuses: []snapcast.Status{multiroomStatus()}})
	handler := srv.Handler()

	var adapter atomic.Bool

	srv.btPresent = adapter.Load

	rec := multiroomRequest(t, handler, http.MethodPost, "/api/multiroom/bluetooth/find", "")
	if rec.Code != http.StatusNotFound || len(out.calls) != 0 {
		t.Fatalf("search without an adapter = %d %s, calls %v", rec.Code, rec.Body, out.calls)
	}

	adapter.Store(true)

	rec = multiroomRequest(t, handler, http.MethodPost, "/api/multiroom/bluetooth/find", "")
	if rec.Code != http.StatusAccepted || !slices.Equal(out.calls, []string{"btfind"}) {
		t.Fatalf("search = %d %s, calls %v", rec.Code, rec.Body, out.calls)
	}

	out.btErr = outputs.ErrNoBluetooth

	rec = multiroomRequest(t, handler, http.MethodPost, "/api/multiroom/bluetooth/find", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("search without Bluetooth = %d %s", rec.Code, rec.Body)
	}

	out.err = outputs.ErrOneBluetooth

	rec = multiroomRequest(t, handler, http.MethodPut, "/api/multiroom/clients/"+airplayRow+"/membership",
		`{"member":true}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("a second Bluetooth output = %d %s", rec.Code, rec.Body)
	}
}

// A Bluetooth speaker this one plays to is forgotten from its row on the Group page: the
// phone settings neither list it nor forget it.
func TestBluetoothOutputIsNoPhone(t *testing.T) {
	t.Parallel()

	srv, out := outputsServer(&fakeMultiroom{statuses: []snapcast.Status{multiroomStatus()}})
	out.btAddr = "AA:BB:CC:DD:EE:01"

	var forgot []string

	srv.ReconfigureForTest(func(o *Options) {
		o.Bluetooth.Paired = func(context.Context, string) (bool, error) { return true, nil }
		o.Bluetooth.Forget = func(_ context.Context, address string) (bool, error) {
			forgot = append(forgot, address)

			return true, nil
		}
	})

	rec := multiroomRequest(t, srv.Handler(), http.MethodPost, "/api/bluetooth/forget",
		`{"address":"AA:BB:CC:DD:EE:01"}`)
	if rec.Code != http.StatusNotFound || len(forgot) != 0 {
		t.Fatalf("forget an output = %d %s, forgot %v", rec.Code, rec.Body, forgot)
	}
}

// Most speakers go by their factory serial, while their AirPlay receiver is named after the
// MAC device id their /api/info gives. The liveness probe reads /api/info anyway, so
// SpeakerAt knows the receiver by that name at any address, also after the speaker is
// announced again or moves. One that misses its probes counts no longer.
func TestSpeakerAtKnowsASerialSpeakersAirPlayName(t *testing.T) {
	t.Parallel()

	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"SERIAL0000000000A","deviceId":"020000000001","name":"Zolder"}`)
	}))
	t.Cleanup(peer.Close)

	at := netip.MustParseAddrPort(peer.Listener.Addr().String())
	zolder := Device{ID: "SERIAL0000000000A", Name: "Zolder", IP: at.Addr().String(), Port: at.Port()}
	elsewhere := netip.MustParseAddr("192.168.1.22")

	srv := testServer()
	srv.SetDevice(zolder)
	srv.probePeers(t.Context())
	srv.SetDevice(zolder)

	if !srv.SpeakerAt(elsewhere, "020000000001") {
		t.Fatal("SpeakerAt does not know a serial speaker's AirPlay receiver by its MAC")
	}

	if srv.SpeakerAt(elsewhere, "020000000002") {
		t.Fatal("SpeakerAt knows another MAC")
	}

	srv.SetDevice(Device{ID: zolder.ID, IP: zolder.IP, Departure: true})
	moved := zolder
	moved.IP = "192.168.1.23"
	srv.SetDevice(moved)

	if !srv.SpeakerAt(netip.Addr{}, "020000000001") || srv.SpeakerAt(netip.Addr{}, "") {
		t.Fatal("SpeakerAt forgot the MAC of a speaker that moved, or matched no address and no id")
	}

	srv.devices.mu.Lock()
	srv.devices.by[zolder.ID].misses = peerMissLimit
	srv.devices.mu.Unlock()

	if srv.SpeakerAt(netip.MustParseAddr(moved.IP), "020000000001") {
		t.Fatal("SpeakerAt counts a speaker that misses its probes")
	}
}
