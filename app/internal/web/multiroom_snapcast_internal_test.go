// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/snapcast"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

type fakeMultiroom struct {
	statuses []snapcast.Status
	volumeID string
	volume   snapcast.Volume
	groupID  string
	clients  []string
	latency  map[string]int
	deleted  []string
}

func (f *fakeMultiroom) GetStatus(context.Context) (snapcast.Status, error) {
	status := f.statuses[0]
	if len(f.statuses) > 1 {
		f.statuses = f.statuses[1:]
	}

	return status, nil
}

func (f *fakeMultiroom) SetVolume(_ context.Context, id string, volume snapcast.Volume) error {
	f.volumeID, f.volume = id, volume

	return nil
}

func (f *fakeMultiroom) SetLatency(_ context.Context, id string, ms int) error {
	if f.latency == nil {
		f.latency = map[string]int{}
	}

	f.latency[id] = ms

	return nil
}

func (f *fakeMultiroom) SetClients(_ context.Context, groupID string, clients []string) error {
	f.groupID, f.clients = groupID, append([]string(nil), clients...)

	return nil
}

func (f *fakeMultiroom) DeleteClient(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)

	return nil
}

func multiroomStatus() snapcast.Status {
	status := snapcast.Status{Groups: []snapcast.Group{
		{ID: "local-group", Clients: nil},
		{ID: "other-group", Clients: nil},
	}}
	client := func(id, configName, hostName, ip string, connected bool, percent int, muted bool) snapcast.ClientInfo {
		var client snapcast.ClientInfo

		client.ID, client.Connected = id, connected
		client.Config.Name, client.Host.Name, client.Host.IP = configName, hostName, ip
		client.Config.Volume = snapcast.Volume{Percent: percent, Muted: muted}

		return client
	}
	status.Groups[0].Clients = []snapcast.ClientInfo{
		client("local", "Living room", "soundtap", "10.0.0.2", true, 20, false),
		client("peer", "", "Kitchen", "10.0.0.3", true, 30, true),
		client("offline", "", "Offline", "10.0.0.4", false, 40, false),
	}
	status.Groups[1].Clients = []snapcast.ClientInfo{client("other", "", "", "10.0.0.5", true, 50, false)}

	return status
}

func multiroomHandler(fake *fakeMultiroom) http.Handler {
	s := testServer()
	s.log = slog.New(slog.DiscardHandler)
	s.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = fake, "local" })

	return s.Handler()
}

func multiroomRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

// A client that dropped out is reported as offline rather than dropped from the
// list: a speaker that silently vanishes reads as a bug in the app.
func TestMultiroomListsConnectedClients(t *testing.T) {
	t.Parallel()

	handler := multiroomHandler(&fakeMultiroom{
		statuses: []snapcast.Status{multiroomStatus()},
		volumeID: "",
		volume:   snapcast.Volume{Percent: 0, Muted: false},
		groupID:  "",
		clients:  nil,
		latency:  nil,
	})

	rec := multiroomRequest(t, handler, http.MethodGet, "/api/multiroom", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d: %s", rec.Code, rec.Body.String())
	}

	var rows []multiroom.Client

	err := json.Unmarshal(rec.Body.Bytes(), &rows)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 4 || rows[0].Name != "Living room" || !rows[0].Current || !rows[0].Member || !rows[0].Connected {
		t.Fatalf("rows = %+v", rows)
	}

	if rows[1].Name != "Kitchen" || rows[1].Percent != 30 || !rows[1].Muted || !rows[1].Member || !rows[1].Connected {
		t.Fatalf("peer = %+v", rows[1])
	}

	if rows[2].Name != "Offline" || rows[2].Connected {
		t.Fatalf("offline = %+v", rows[2])
	}

	if rows[3].Name != "other" || rows[3].Member || rows[3].GroupID != "other-group" {
		t.Fatalf("other = %+v", rows[3])
	}
}

func TestMultiroomVolumeAndMembership(t *testing.T) {
	t.Parallel()

	fake := &fakeMultiroom{
		statuses: []snapcast.Status{multiroomStatus(), multiroomStatus()},
		volumeID: "",
		volume:   snapcast.Volume{Percent: 0, Muted: false},
		groupID:  "",
		clients:  nil,
		latency:  nil,
	}
	handler := multiroomHandler(fake)

	rec := multiroomRequest(
		t,
		handler,
		http.MethodPut,
		"/api/multiroom/clients/peer/volume",
		`{"percent":61,"muted":true}`,
	)
	if rec.Code != http.StatusOK || fake.volumeID != "peer" || fake.volume != (snapcast.Volume{
		Percent: 61,
		Muted:   true,
	}) {
		t.Fatalf("volume = %d id=%q value=%+v", rec.Code, fake.volumeID, fake.volume)
	}

	rec = multiroomRequest(t, handler, http.MethodPut, "/api/multiroom/clients/peer/membership", `{"member":false}`)
	if rec.Code != http.StatusOK || fake.groupID != "local-group" ||
		len(fake.clients) != 2 || fake.clients[0] != "local" || fake.clients[1] != "offline" ||
		fake.volumeID != "peer" || fake.volume != (snapcast.Volume{Percent: 30, Muted: true}) {
		t.Fatalf("membership = %d group=%q clients=%v", rec.Code, fake.groupID, fake.clients)
	}
}

func TestMultiroomValidation(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		path string
		body string
		want int
	}{
		{"/api/multiroom/clients/bad%2Fid/volume", `{"percent":10,"muted":false}`, http.StatusBadRequest},
		{"/api/multiroom/clients/peer%232/volume", `{"percent":10,"muted":false}`, http.StatusNotFound},
		{"/api/multiroom/clients/peer/volume", `{"percent":101,"muted":false}`, http.StatusBadRequest},
		{"/api/multiroom/clients/peer/volume", `{"percent":10}`, http.StatusBadRequest},
		{"/api/multiroom/clients/missing/volume", `{"percent":10,"muted":false}`, http.StatusNotFound},
		{"/api/multiroom/clients/local/membership", `{"member":false}`, http.StatusBadRequest},
	} {
		handler := multiroomHandler(&fakeMultiroom{
			statuses: []snapcast.Status{multiroomStatus()},
			volumeID: "",
			volume:   snapcast.Volume{Percent: 0, Muted: false},
			groupID:  "",
			clients:  nil,
			latency:  nil,
		})

		rec := multiroomRequest(t, handler, http.MethodPut, testCase.path, testCase.body)
		if rec.Code != testCase.want {
			t.Errorf("PUT %s = %d, want %d: %s", testCase.path, rec.Code, testCase.want, rec.Body.String())
		}
	}
}

// Latency and "last seen" are the two numbers that explain a group that is out of
// sync or short a speaker, so they have to survive the mapping to JSON.
func TestMultiroomReportsLatencyAndLastSeen(t *testing.T) {
	t.Parallel()

	status := multiroomStatus()
	status.Groups[0].Clients[1].Config.Latency = 120
	status.Groups[0].Clients[2].LastSeen.Sec = time.Now().Unix() - 90

	handler := multiroomHandler(&fakeMultiroom{
		statuses: []snapcast.Status{status},
		volumeID: "",
		volume:   snapcast.Volume{Percent: 0, Muted: false},
		groupID:  "",
		clients:  nil,
		latency:  nil,
	})

	var rows []multiroom.Client

	err := json.Unmarshal(multiroomRequest(t, handler, http.MethodGet, "/api/multiroom", "").Body.Bytes(), &rows)
	if err != nil {
		t.Fatal(err)
	}

	if rows[1].Latency != 120 {
		t.Errorf("latency = %d, want 120", rows[1].Latency)
	}

	if rows[2].LastSeenAgo < 80 || rows[2].LastSeenAgo > 200 {
		t.Errorf("lastSeenAgo = %d, want about 90", rows[2].LastSeenAgo)
	}
	// A connected client has no "last seen": it is being seen now.
	if rows[1].LastSeenAgo != 0 {
		t.Errorf("connected client reports lastSeenAgo = %d", rows[1].LastSeenAgo)
	}
}

// A follower's list is its own snapserver's; its own row names the leader whose list is
// the group it plays in, and no other row does (the test computer, 2026-11-28).
func TestMultiroomFollowerNamesItsLeader(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	err := multiroom.WriteFollow(filepath.Join(dir, "multiroom-server"), "192.0.2.10", "SERIAL0000000000A")
	if err != nil {
		t.Fatal(err)
	}

	srv := testServer()
	srv.log = slog.New(slog.DiscardHandler)
	srv.ReconfigureForTest(func(o *Options) {
		o.Multiroom.Backend, o.Multiroom.LocalID = &fakeMultiroom{
			statuses: []snapcast.Status{multiroomStatus()},
			volumeID: "",
			volume:   snapcast.Volume{Percent: 0, Muted: false},
			groupID:  "",
			clients:  nil,
			latency:  nil,
		}, "local"
	})
	srv.homeDir = dir

	var rows []multiroom.Client

	err = json.Unmarshal(multiroomRequest(t, srv.Handler(), http.MethodGet, "/api/multiroom", "").Body.Bytes(), &rows)
	if err != nil {
		t.Fatal(err)
	}

	for _, row := range rows {
		want, wantID := "", ""
		if row.Current {
			want, wantID = "192.0.2.10", "SERIAL0000000000A"
		}

		if row.Leader != want || row.LeaderDeviceID != wantID {
			t.Errorf("row %s: leader %q / %q, want %q / %q", row.ID, row.Leader, row.LeaderDeviceID, want, wantID)
		}
	}
}

// A leave that names a leader is that leader's to give: a follower that already follows
// another speaker keeps that follow when its old leader releases it (a take-out or its
// standby arriving late). It left the new group (2026-12-27 review).
func TestLeaveNamingAnotherLeaderKeepsTheFollow(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	srv := testServer()
	srv.homeDir = dir
	srv.restartSnapclient = func() {}
	srv.selectSource = func(context.Context, string) error { return nil }
	path := filepath.Join(dir, "multiroom-server")

	err := multiroom.WriteFollow(path, "10.0.1.126", "SERIALB")
	if err != nil {
		t.Fatal(err)
	}

	post := func(body, from string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
			strings.NewReader(body))
		req.RemoteAddr = from
		srv.postMultiroomFollow(rec, req)

		return rec.Code
	}

	if code := post(`{"host":"","id":"SERIALA"}`, "10.0.1.200:80"); code != http.StatusOK {
		t.Fatalf("leave naming another leader = %d", code)
	}

	if host, id := multiroom.ReadFollow(path); host != "10.0.1.126" || id != "SERIALB" {
		t.Fatalf("follow after another leader's release = %q %q", host, id)
	}

	// Its leader's release counts from any of that leader's addresses.
	err = multiroom.WriteFollow(path, "10.0.1.126", "SERIALB")
	if err != nil {
		t.Fatal(err)
	}

	if code := post(`{"host":"","id":"SERIALB"}`, "10.0.2.126:80"); code != http.StatusOK {
		t.Fatalf("leave from its leader's other address = %d", code)
	}

	if host, _ := multiroom.ReadFollow(path); host != "" {
		t.Fatalf("its own leader's release kept the follow of %q", host)
	}

	// Following nobody, a late release leaves it where it is: nothing to stop.
	sources := 0
	srv.selectSource = func(context.Context, string) error {
		sources++

		return nil
	}

	if code := post(`{"host":"","id":"SERIALB"}`, "10.0.1.126:80"); code != http.StatusOK || sources != 0 {
		t.Fatalf("late release on a speaker following nobody = %d, %d source changes", code, sources)
	}

	srv.selectSource = func(context.Context, string) error { return nil }

	err = multiroom.WriteFollow(path, "10.0.1.126", "SERIALB")
	if err != nil {
		t.Fatal(err)
	}

	// From its leader's own address the leave counts whatever id it names: a follow stored
	// with a wrong id must not hold out against its leader's release.
	if code := post(`{"host":"","id":"SERIALC"}`, "10.0.1.126:80"); code != http.StatusOK {
		t.Fatalf("leave from its leader = %d", code)
	}

	if host, _ := multiroom.ReadFollow(path); host != "" {
		t.Fatalf("its own leader's release kept the follow of %q", host)
	}

	// A leader that stopped waiting still has its release carried out: half done, the
	// follow was gone and the speaker stayed on MULTIROOM.
	err = multiroom.WriteFollow(path, "10.0.1.126", "SERIALB")
	if err != nil {
		t.Fatal(err)
	}

	srv.selectSource = func(ctx context.Context, _ string) error { return ctx.Err() }
	gone, stop := context.WithCancel(t.Context())
	stop()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(gone, http.MethodPost, "/api/multiroom/follow",
		strings.NewReader(`{"host":"","id":"SERIALB"}`))
	req.RemoteAddr = "10.0.1.126:80"
	srv.postMultiroomFollow(rec, req)

	if host, _ := multiroom.ReadFollow(path); rec.Code != http.StatusOK || host != "" {
		t.Fatalf("release from a leader that stopped waiting = %d, follow %q", rec.Code, host)
	}
}

// Following another speaker is one setting and one restart. The wrapper the boot script
// supervises reads that setting, so what this endpoint has to get right is the file, the
// kick, and refusing anything that would not survive being pasted onto a command line.
func TestFollowAnotherSpeakerWritesTheSettingAndKicksTheClient(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kicks := 0
	sources := []string{}
	srv := testServer()
	srv.homeDir = dir
	srv.restartSnapclient = func() { kicks++ }
	srv.selectSource = func(_ context.Context, source string) error {
		sources = append(sources, source)

		return nil
	}
	path := filepath.Join(dir, "multiroom-server")

	post := func(body string) int {
		w := httptest.NewRecorder()
		srv.postMultiroomFollow(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
			strings.NewReader(body)))

		return w.Code
	}

	if code := post(`{"host":"10.0.1.126"}`); code != http.StatusOK {
		t.Fatalf("follow returned %d", code)
	}

	got, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(string(got)) != "10.0.1.126" {
		t.Fatalf("setting = %q, %v", got, err)
	}

	if kicks != 1 {
		t.Errorf("snapclient kicked %d times, want 1", kicks)
	}

	if code := post(`{"host":""}`); code != http.StatusOK {
		t.Fatalf("unfollow returned %d", code)
	}

	_, err = os.Stat(path)
	if !os.IsNotExist(err) {
		t.Errorf("setting survived unfollow: %v", err)
	}

	if len(sources) != 2 || sources[0] != "MULTIROOM" || sources[1] != "STANDBY" {
		t.Errorf("sources = %v, want [MULTIROOM STANDBY]", sources)
	}

	// A host that is not a host never reaches the file, and never kicks anything.
	for _, bad := range []string{
		`{"host":"192.168.1.1 --player alsa"}`, `{"host":"$(reboot)"}`,
		`{"host":"a;b"}`, `{"host":"-x"}`,
	} {
		if code := post(bad); code != http.StatusBadRequest {
			t.Errorf("%s returned %d, want 400", bad, code)
		}
	}

	if kicks != 2 {
		t.Errorf("snapclient kicked %d times after the bad hosts, want 2", kicks)
	}
}

// A follower starts in the order a local source does: the old source stops, the source
// switches (the Mixer's hold closes), and only then does the leader's stream come in.
// The client used to restart first, ahead of the hold.
func TestFollowSwitchesTheSourceBeforeTheStream(t *testing.T) {
	t.Parallel()

	var steps []string

	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.sourceChanging = func(source string) { steps = append(steps, "stop old for "+source) }
	srv.restartSnapclient = func() { steps = append(steps, "stream") }
	srv.selectSource = func(_ context.Context, source string) error {
		steps = append(steps, "select "+source)

		return nil
	}
	rec := httptest.NewRecorder()
	srv.postMultiroomFollow(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
		strings.NewReader(`{"host":"10.0.1.126"}`)))

	want := []string{"stop old for MULTIROOM", "select MULTIROOM", "stream"}
	if rec.Code != http.StatusOK || !slices.Equal(steps, want) {
		t.Fatalf("follow = %d, steps %q, want %q", rec.Code, steps, want)
	}
}

// Inviting is the same handover seen from the other side: the speaker the user is looking
// at calls the other one, because the browser may not.
func TestInviteAnotherSpeakerCallsItWithThisSpeakersAddress(t *testing.T) {
	t.Parallel()

	var got struct {
		path, body string
	}

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.path, got.body = r.URL.Path, string(b)

		writeJSON(w, http.StatusOK, map[string]string{"following": "10.0.0.1"})
	}))
	defer other.Close()

	host := strings.TrimPrefix(other.URL, "http://")

	anchors := 0
	srv := testServer()
	srv.selfAddress = func(context.Context) string { return "10.0.0.1" }
	srv.wantAnchor = func() { anchors++ }
	rec := httptest.NewRecorder()
	srv.postMultiroomInvite(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/invite",
		strings.NewReader(`{"ip":"`+host+`"}`)))

	if rec.Code != http.StatusOK {
		t.Fatalf("invite returned %d: %s", rec.Code, rec.Body.String())
	}
	// About to lead: the parked anchor starts while the other speaker switches over.
	if anchors != 1 {
		t.Errorf("anchor wanted %d times, want 1", anchors)
	}

	if got.path != "/api/multiroom/follow" {
		t.Errorf("called %q", got.path)
	}

	if !strings.Contains(got.body, `"host":"10.0.0.1"`) {
		t.Errorf("body = %q, want this speaker's own address", got.body)
	}

	rec = httptest.NewRecorder()
	srv.postMultiroomInvite(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/invite",
		strings.NewReader(`{"ip":"1.2.3.4 --player alsa"}`)))

	if rec.Code != http.StatusBadRequest {
		t.Errorf("a host with a second word returned %d, want 400", rec.Code)
	}
}

// An invite to a .local name goes to the address it resolved to: the dial's own resolver
// asks the router's DNS, which does not know the name, so the invite never arrived.
func TestInviteOfALocalNameDialsItsAddress(t *testing.T) {
	t.Parallel()

	var got string

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Host

		writeJSON(w, http.StatusOK, map[string]string{"following": "10.0.0.1"})
	}))
	defer other.Close()

	_, port, _ := net.SplitHostPort(strings.TrimPrefix(other.URL, "http://"))

	srv := testServer()
	srv.selfAddress = func(context.Context) string { return "10.0.0.1" }
	srv.peer.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != "keuken.local" {
			return nil, errNoSuchHost
		}

		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	rec := httptest.NewRecorder()
	srv.postMultiroomInvite(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/invite",
		strings.NewReader(`{"ip":"keuken.local:`+port+`"}`)))

	if rec.Code != http.StatusOK || got != "127.0.0.1:"+port {
		t.Fatalf("invite returned %d (%s), the speaker was called as %q", rec.Code, rec.Body.String(), got)
	}

	for target, want := range map[string]string{
		"keuken.local": "192.0.2.8", "Keuken.LOCAL.:8080": "192.0.2.8:8080",
		"keuken:8080": "keuken:8080", "192.0.2.9": "192.0.2.9", "foo.localhost": "foo.localhost",
	} {
		if dial := inviteDial(target, netip.MustParseAddr("192.0.2.8")); dial != want {
			t.Errorf("inviteDial(%q) = %q, want %q", target, dial, want)
		}
	}
}

// The stream port opens to an invited speaker only once it took the invite, and only at the
// address checked before the call: a speaker that refuses, or never answers, gets nothing.
func TestInviteOpensTheStreamPortOnlyAfterTheInviteIsTaken(t *testing.T) {
	t.Parallel()

	var (
		mu      sync.Mutex
		allowed []string
	)

	srv := testServer()
	srv.peer.allowFollower = func(_ context.Context, host string) {
		mu.Lock()
		defer mu.Unlock()

		allowed = append(allowed, host)
	}
	status := atomic.Int32{}

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		early := len(allowed)
		mu.Unlock()

		if early != 0 {
			t.Error("the stream port opened before the invite was answered")
		}

		writeJSON(w, int(status.Load()), map[string]string{})
	}))
	defer other.Close()

	srv.selfAddress = func(context.Context) string { return "10.0.0.1" }
	invite := func() int {
		rec := httptest.NewRecorder()
		srv.postMultiroomInvite(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/api/multiroom/invite", strings.NewReader(`{"ip":"`+strings.TrimPrefix(other.URL, "http://")+`"}`)))

		return rec.Code
	}

	status.Store(http.StatusConflict)

	if code := invite(); code != http.StatusBadGateway || len(allowed) != 0 {
		t.Fatalf("refused invite: %d, allowed %v; want 502 and the port shut", code, allowed)
	}

	status.Store(http.StatusOK)

	if code := invite(); code != http.StatusOK || !slices.Equal(allowed, []string{"127.0.0.1"}) {
		t.Fatalf("taken invite: %d, allowed %v; want 200 and the checked address", code, allowed)
	}
}

// A speaker counts as leading from the moment its invite was taken, while the firewall rule
// for the invited speaker is still being added.
func TestInviteCountsBeforeTheFirewallRule(t *testing.T) {
	t.Parallel()

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{})
	}))
	defer other.Close()

	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.log = slog.New(slog.DiscardHandler)
	srv.selfAddress = func(context.Context) string { return "10.0.0.1" }

	ledDuringAllow := false
	srv.peer.allowFollower = func(ctx context.Context, _ string) { ledDuringAllow = srv.leads(ctx) }

	rec := httptest.NewRecorder()
	srv.postMultiroomInvite(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/multiroom/invite", strings.NewReader(`{"ip":"`+strings.TrimPrefix(other.URL, "http://")+`"}`)))

	if rec.Code != http.StatusOK || !ledDuringAllow {
		t.Fatalf("invite returned %d, led while the firewall rule was added: %v; want 200 and true",
			rec.Code, ledDuringAllow)
	}
}

// A speaker others listen to refuses to follow (no loops, no chains); leaving is always
// allowed.
func TestFollowRefusedWhileLeadingListeners(t *testing.T) {
	t.Parallel()

	var leader snapcast.ClientInfo

	leader.ID, leader.Connected = "soundtap-self", true

	var listener snapcast.ClientInfo

	listener.ID, listener.Connected = "soundtap-other", true
	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.snapclientID = leader.ID
	srv.multiroom = &fakeMultiroom{
		statuses: []snapcast.Status{{Groups: []snapcast.Group{
			{ID: "g", Clients: []snapcast.ClientInfo{leader, listener}},
		}}},
		volumeID: "", volume: snapcast.Volume{Percent: 0, Muted: false}, groupID: "", clients: nil, latency: nil,
	}

	post := func(body string) int {
		w := httptest.NewRecorder()
		srv.postMultiroomFollow(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
			strings.NewReader(body)))

		return w.Code
	}
	if code := post(`{"host":"10.0.1.126"}`); code != http.StatusConflict {
		t.Fatalf("follow while leading returned %d, want 409", code)
	}

	if code := post(`{"host":""}`); code != http.StatusOK {
		t.Fatalf("leave returned %d, want 200", code)
	}
}

// A leader whose follower has just joined, before that follower's snapclient is connected,
// still refuses to follow another speaker: it leads from the follower's first ask.
func TestFollowRefusedRightAfterAFollowerJoined(t *testing.T) {
	t.Parallel()

	leader := testServer()
	leader.peer.allowFollower = func(context.Context, string) {}
	leader.homeDir = t.TempDir()
	leader.log = slog.New(slog.DiscardHandler)

	listen := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/listen", nil)
	listen.RemoteAddr = "192.168.1.9:51000"
	leader.postMultiroomListen(httptest.NewRecorder(), listen)

	w := httptest.NewRecorder()
	leader.postMultiroomFollow(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
		strings.NewReader(`{"host":"10.0.1.126"}`)))

	if w.Code != http.StatusConflict {
		t.Fatalf("follow by a leader with a follower just joined returned %d, want 409", w.Code)
	}

	leader.listenMu.Lock()
	for addr := range leader.listenFrom {
		leader.listenFrom[addr] = time.Now().Add(-listenHold)
	}
	leader.listenMu.Unlock()

	if leader.leads(t.Context()) {
		t.Fatal("a follower's ask still counts after listenHold")
	}
}

// postListenAsk posts a follower's listen ask from addr to srv and fails the test unless it is
// taken.
func postListenAsk(t *testing.T, srv *Server, addr string) {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/listen", nil)
	req.RemoteAddr = addr + ":51000"
	srv.postMultiroomListen(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("listen ask from %s returned %d", addr, rec.Code)
	}
}

// postFollow asks srv to follow host and returns the status.
func postFollow(t *testing.T, srv *Server, host string) int {
	t.Helper()

	w := httptest.NewRecorder()
	srv.postMultiroomFollow(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
		strings.NewReader(`{"host":"`+host+`"}`)))

	return w.Code
}

// newFollowTestServer is a speaker with a settings directory that follows nobody.
func newFollowTestServer(t *testing.T) *Server {
	t.Helper()

	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.log = slog.New(slog.DiscardHandler)

	return srv
}

// stubFollowPeers replaces the peer calls of a follow: the peer at any host answers with
// leader as whom it follows, and confirms the listen.
func stubFollowPeers(srv *Server) {
	srv.peer.allowFollower = func(context.Context, string) {}
	srv.peer.confirmListen = func(context.Context, string) (string, error) { return "", nil }
	srv.peer.commitListen = func(context.Context, string, string) error { return nil }
	srv.peer.role = func(context.Context, string) (string, bool) { return "", true }
	srv.peer.listenInBackground = func(string) func(context.Context) { return func(context.Context) {} }
}

// realPeers makes srv ask the peers' real role, reservation and commit routes at the port
// of the test server at url.
func realPeers(srv *Server, url string) {
	srv.peer.role, srv.peer.confirmListen, srv.peer.commitListen = nil, nil, nil
	srv.peer.port = url[strings.LastIndex(url, ":")+1:]
}

// A leader whose follower has just left may follow that speaker at once: the follower's last
// ask, up to listenHold old, is no reason to refuse its invite (409 on alpha.36 and alpha.40).
// The peer is a real speaker, so its role answer, reservation and commit are the real ones.
func TestFollowTheSpeakerThatJustStoppedFollowing(t *testing.T) {
	t.Parallel()

	peer := newFollowTestServer(t)
	stubFollowPeers(peer)

	peerHTTP := httptest.NewServer(peer.Handler())

	defer peerHTTP.Close()

	leader := newFollowTestServer(t)
	stubFollowPeers(leader)
	realPeers(leader, peerHTTP.URL)
	postListenAsk(t, leader, "127.0.0.1")

	if code := postFollow(t, leader, "127.0.0.1"); code != http.StatusOK {
		t.Fatalf("follow of the speaker that just stopped following returned %d, want 200", code)
	}

	if host, _ := leader.Follow(); host != "127.0.0.1" {
		t.Fatalf("follows %q, want 127.0.0.1", host)
	}

	peer.listenMu.Lock()
	reservations := len(peer.listenReservations)
	peer.listenMu.Unlock()

	if reservations != 0 || !peer.askedWithin(netip.MustParseAddr("127.0.0.1")) {
		t.Fatalf("the peer kept %d reservations or did not record the committed follower", reservations)
	}

	if leader.askedWithin(netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("a follower's ask outlived the follow")
	}
}

// Only the ask of the speaker being followed is left out. A fresh ask from any other speaker
// still refuses the follow; once older than listenHold it does not.
func TestFollowKeepsTheHoldOfAnotherFollower(t *testing.T) {
	t.Parallel()

	leader := newFollowTestServer(t)
	stubFollowPeers(leader)
	postListenAsk(t, leader, "10.0.1.126")
	postListenAsk(t, leader, "10.0.1.127")

	if code := postFollow(t, leader, "10.0.1.126"); code != http.StatusConflict {
		t.Fatalf("follow while another follower asked returned %d, want 409", code)
	}

	if host, _ := leader.Follow(); host != "" {
		t.Fatalf("refused follow left %q", host)
	}

	leader.listenMu.Lock()
	leader.listenFrom[netip.MustParseAddr("10.0.1.127")] = time.Now().Add(-listenHold)
	leader.listenMu.Unlock()

	if code := postFollow(t, leader, "10.0.1.126"); code != http.StatusOK {
		t.Fatalf("follow after the other ask went stale returned %d, want 200", code)
	}

	if host, _ := leader.Follow(); host != "10.0.1.126" {
		t.Fatalf("follows %q, want 10.0.1.126", host)
	}
}

// A name may stand for more than one speaker, so it leaves out no ask: with a name that
// resolves to the peer and to a speaker that still follows this one, the follow is refused
// though every call to the peer succeeds.
func TestFollowOfANameKeepsEveryHold(t *testing.T) {
	t.Parallel()

	leader := newFollowTestServer(t)
	stubFollowPeers(leader)
	leader.peer.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.1.126"), netip.MustParseAddr("10.0.1.127")}, nil
	}
	postListenAsk(t, leader, "10.0.1.127")

	if code := postFollow(t, leader, "peer.example"); code != http.StatusConflict {
		t.Fatalf("follow of an ambiguous name returned %d, want 409", code)
	}

	if host, _ := leader.Follow(); host != "" {
		t.Fatalf("refused follow left %q", host)
	}
}

// A .local name is followed at its address: the speaker's own resolver does not know the
// name, and the listen ask to it failed with 502 (ST10, 0.1.0-alpha.44). A name that does
// not resolve is refused before anything changes.
func TestFollowOfALocalNameFollowsItsAddress(t *testing.T) {
	t.Parallel()

	srv := newFollowTestServer(t)
	stubFollowPeers(srv)
	srv.peer.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host == "keuken.local" {
			return []netip.Addr{netip.MustParseAddr("10.0.1.126")}, nil
		}

		return nil, errNoSuchHost
	}

	var asked []string

	srv.peer.confirmListen = func(_ context.Context, host string) (string, error) {
		asked = append(asked, host)

		return "", nil
	}

	if code := postFollow(t, srv, "zolder.local"); code != http.StatusBadGateway {
		t.Fatalf("follow of a name that does not resolve returned %d, want 502", code)
	}

	if code := postFollow(t, srv, "keuken.local"); code != http.StatusOK {
		t.Fatalf("follow of keuken.local returned %d, want 200", code)
	}

	if host, _ := srv.Follow(); host != "10.0.1.126" {
		t.Fatalf("follows %q, want its address 10.0.1.126", host)
	}

	if !slices.Equal(asked, []string{"10.0.1.126"}) {
		t.Fatalf("listen asked of %q, want only 10.0.1.126", asked)
	}
}

// A peer that does not say whom it follows may still follow this speaker, so its own ask
// keeps counting, whether its listen route takes a plain ask (an old speaker) or refuses.
func TestFollowKeepsTheHoldOfAPeerOfUnknownRole(t *testing.T) {
	t.Parallel()

	for _, listen := range []int{http.StatusNoContent, http.StatusConflict} {
		t.Run(strconv.Itoa(listen), func(t *testing.T) {
			t.Parallel()

			legacy := http.NewServeMux()
			legacy.HandleFunc("POST /api/multiroom/listen", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(listen)
			})

			peerHTTP := httptest.NewServer(legacy)
			defer peerHTTP.Close()

			leader := newFollowTestServer(t)
			leader.peer.allowFollower = func(context.Context, string) {}
			leader.peer.role = nil
			leader.peer.port = peerHTTP.URL[strings.LastIndex(peerHTTP.URL, ":")+1:]
			postListenAsk(t, leader, "127.0.0.1")

			if code := postFollow(t, leader, "127.0.0.1"); code != http.StatusConflict {
				t.Fatalf("follow of a peer of unknown role returned %d, want 409", code)
			}

			if host, _ := leader.Follow(); host != "" {
				t.Fatalf("refused follow left %q", host)
			}
		})
	}
}

// Only a host given as a string says whom the peer follows: an answer of {}, null or a null
// host is no role, and the peer's own ask keeps counting. A peer that answers "" may be
// followed at once.
func TestFollowNeedsAnExplicitPeerRole(t *testing.T) {
	t.Parallel()

	for body, want := range map[string]int{
		`{}`: http.StatusConflict, `null`: http.StatusConflict, `{"host":null}`: http.StatusConflict,
		`{"host":""}`: http.StatusOK,
	} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()

			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/multiroom/leader", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, body)
			})
			mux.HandleFunc("POST /api/multiroom/listen", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})

			peerHTTP := httptest.NewServer(mux)
			defer peerHTTP.Close()

			leader := newFollowTestServer(t)
			stubFollowPeers(leader)
			leader.peer.confirmListen, leader.peer.role = nil, nil
			leader.peer.port = peerHTTP.URL[strings.LastIndex(peerHTTP.URL, ":")+1:]
			postListenAsk(t, leader, "127.0.0.1")

			if code := postFollow(t, leader, "127.0.0.1"); code != want {
				t.Fatalf("follow of a peer answering %s returned %d, want %d", body, code, want)
			}

			wantHost := ""
			if want == http.StatusOK {
				wantHost = "127.0.0.1"
			}

			if host, _ := leader.Follow(); host != wantHost {
				t.Fatalf("follows %q, want %q", host, wantHost)
			}
		})
	}
}

// A follow clears the asks it found only within its own role change. Here it is held between
// the join and that cleanup while the speaker leaves again and a new follower asks: the
// new ask and the leading marker must outlive the older follow.
func TestOlderFollowCannotClearALaterListener(t *testing.T) {
	t.Parallel()

	leader := newFollowTestServer(t)
	stubFollowPeers(leader)

	joined := make(chan struct{}, 2)
	leader.restartSnapclient = func() { joined <- struct{}{} }
	// The peer's own ask, which the follow leaves out, marks the speaker as leading.
	postListenAsk(t, leader, "10.0.1.126")

	// The cleanup takes leadMu to remove the marker; holding it stops the follow there.
	leader.leadMu.Lock()

	first := make(chan int, 1)

	go func() { first <- postFollow(t, leader, "10.0.1.126") }()

	<-joined

	later := make(chan int, 1)

	go func() {
		if code := postFollow(t, leader, ""); code != http.StatusOK {
			later <- code

			return
		}

		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/listen", nil)
		req.RemoteAddr = "10.0.1.127:51000"
		leader.postMultiroomListen(rec, req)

		later <- rec.Code
	}()

	// With the cleanup in the role change, the leave waits for it; let a leave that does
	// not wait get its listener in first.
	laterCode := 0

	select {
	case laterCode = <-later:
	case <-time.After(200 * time.Millisecond):
	}

	leader.leadMu.Unlock()

	if code := <-first; code != http.StatusOK {
		t.Fatalf("first follow returned %d", code)
	}

	if laterCode == 0 {
		laterCode = <-later
	}

	if laterCode != http.StatusNoContent {
		t.Fatalf("leave or later ask returned %d", laterCode)
	}

	if !leader.askedWithin(netip.MustParseAddr("10.0.1.127")) {
		t.Fatal("an older follow cleared a later listener's ask")
	}

	_, err := os.Stat(filepath.Join(leader.homeDir, "multiroom-leading"))
	if err != nil {
		t.Fatalf("an older follow removed the later leader's marker: %v", err)
	}
}

// The peer's ask that arrives while the follow waits for its listen confirmation is checked
// again under the role lock: a peer that now follows this speaker is refused.
func TestFollowRefusesAPeerThatAskedDuringConfirmation(t *testing.T) {
	t.Parallel()

	started, release := make(chan struct{}), make(chan struct{})
	leader := newFollowTestServer(t)
	stubFollowPeers(leader)
	leader.peer.confirmListen = func(context.Context, string) (string, error) {
		close(started)
		<-release

		return "", nil
	}
	done := make(chan int, 1)

	go func() { done <- postFollow(t, leader, "10.0.1.126") }()

	<-started
	postListenAsk(t, leader, "10.0.1.126")
	// The peer followed nobody when the follow started and follows this speaker now.
	leader.peer.role = func(context.Context, string) (string, bool) { return "10.0.1.1", true }

	close(release)

	if code := <-done; code != http.StatusConflict {
		t.Fatalf("follow of a peer that asked meanwhile returned %d, want 409", code)
	}

	if host, _ := leader.Follow(); host != "" {
		t.Fatalf("refused follow left %q", host)
	}
}

// A follow must wait for the leader to confirm the listen request.
func TestFollowWaitsForListenAsk(t *testing.T) {
	t.Parallel()

	started, release := make(chan struct{}), make(chan struct{})
	srv := testServer()
	srv.peer.confirmListen = func(context.Context, string) (string, error) {
		close(started)
		<-release

		return "test", nil
	}
	srv.homeDir = t.TempDir()
	srv.log = slog.New(slog.DiscardHandler)
	done := make(chan int, 1)

	go func() {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/multiroom/follow",
			strings.NewReader(`{"host":"10.0.1.126"}`))
		srv.postMultiroomFollow(w, req)

		done <- w.Code
	}()

	<-started

	select {
	case code := <-done:
		close(release)
		t.Fatalf("follow returned %d before the listen ask completed", code)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	if code := <-done; code != http.StatusOK {
		t.Fatalf("follow returned %d", code)
	}
}

func TestFollowFailsWhenListenIsNotConfirmed(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.peer.confirmListen = func(context.Context, string) (string, error) { return "", context.DeadlineExceeded }
	srv.homeDir = t.TempDir()
	srv.log = slog.New(slog.DiscardHandler)
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
		strings.NewReader(`{"host":"10.0.1.126"}`))
	srv.postMultiroomFollow(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("follow returned %d, want 502", rec.Code)
	}

	if host, _ := srv.Follow(); host != "" {
		t.Fatalf("failed follow changed leader to %q", host)
	}
}

func TestRequestListenChecksLeaderResponse(t *testing.T) {
	t.Parallel()

	var status atomic.Int32

	status.Store(http.StatusNoContent)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
	}))

	defer server.Close()

	srv := testServer()
	srv.peer.port = server.URL[strings.LastIndex(server.URL, ":")+1:]

	err := srv.requestListen(t.Context(), "127.0.0.1")
	if err != nil {
		t.Fatalf("confirmed listen: %v", err)
	}

	status.Store(http.StatusServiceUnavailable)

	err = srv.requestListen(t.Context(), "127.0.0.1")
	if err == nil {
		t.Fatal("listen accepted an error response")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err = srv.requestListen(ctx, "127.0.0.1")
	if err == nil {
		t.Fatal("listen accepted a canceled request")
	}
}

// A later leave or a listener arriving while confirmation is delayed wins over the join.
func TestDelayedFollowDoesNotOverrideLeaveOrNewListener(t *testing.T) {
	t.Parallel()

	for _, leave := range []bool{true, false} {
		t.Run(strconv.FormatBool(leave), func(t *testing.T) {
			t.Parallel()

			started, release := make(chan struct{}), make(chan struct{})
			srv := testServer()
			srv.peer.confirmListen = func(context.Context, string) (string, error) {
				close(started)
				<-release

				return "test", nil
			}
			srv.homeDir = t.TempDir()
			srv.log = slog.New(slog.DiscardHandler)
			done := make(chan int, 1)

			go func() {
				w := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/multiroom/follow",
					strings.NewReader(`{"host":"10.0.1.126"}`))
				srv.postMultiroomFollow(w, req)

				done <- w.Code
			}()

			<-started

			if leave {
				rec := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
					strings.NewReader(`{"host":""}`))
				srv.postMultiroomFollow(rec, req)

				if rec.Code != http.StatusOK {
					t.Fatalf("leave returned %d", rec.Code)
				}
			} else {
				srv.group.WithRoleLock(func() { srv.noteListen(netip.Addr{}) })
			}

			close(release)

			if code := <-done; code != http.StatusConflict {
				t.Fatalf("delayed follow returned %d", code)
			}

			if host, _ := srv.Follow(); host != "" {
				t.Fatalf("followed %q", host)
			}
		})
	}
}

// A later regroup must not be overwritten when an older leader answers late.
func TestDelayedFollowDoesNotOverrideRegroup(t *testing.T) {
	t.Parallel()

	started, release := make(chan struct{}), make(chan struct{})
	srv := testServer()
	srv.peer.confirmListen = func(_ context.Context, host string) (string, error) {
		if host == "10.0.1.126" {
			close(started)
			<-release
		}

		return "test", nil
	}
	srv.homeDir = t.TempDir()
	srv.log = slog.New(slog.DiscardHandler)

	post := func(host string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/multiroom/follow",
			strings.NewReader(`{"host":"`+host+`"}`))
		srv.postMultiroomFollow(rec, req)

		return rec.Code
	}

	done := make(chan int, 1)

	go func() { done <- post("10.0.1.126") }()

	<-started

	if code := post("10.0.1.127"); code != http.StatusOK {
		close(release)
		<-done
		t.Fatalf("newer follow returned %d", code)
	}

	close(release)

	if code := <-done; code != http.StatusConflict {
		t.Fatalf("older follow returned %d", code)
	}

	if host, _ := srv.Follow(); host != "10.0.1.127" {
		t.Fatalf("followed %q, want newer leader", host)
	}
}

// A real invite invokes the follower, which calls back to the leader to reserve and commit.
func TestInviteLeaveAndReinviteWithRealCallback(t *testing.T) {
	t.Parallel()

	leader := testServer()
	leader.peer.allowFollower = func(context.Context, string) {}
	leader.homeDir = t.TempDir()
	leader.log = slog.New(slog.DiscardHandler)
	leader.selfAddress = func(context.Context) string { return "127.0.0.1" }

	leaderHTTP := httptest.NewServer(leader.Handler())
	defer leaderHTTP.Close()

	follower := testServer()
	follower.peer.allowFollower = func(context.Context, string) {}
	follower.peer.confirmListen, follower.peer.commitListen = nil, nil
	follower.peer.port = leaderHTTP.URL[strings.LastIndex(leaderHTTP.URL, ":")+1:]
	follower.homeDir = t.TempDir()
	follower.log = slog.New(slog.DiscardHandler)

	followerHTTP := httptest.NewServer(follower.Handler())
	defer followerHTTP.Close()

	for range 2 {
		rec := httptest.NewRecorder()
		body := `{"ip":"` + strings.TrimPrefix(followerHTTP.URL, "http://") + `"}`
		leader.postMultiroomInvite(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/api/multiroom/invite", strings.NewReader(body)))

		if rec.Code != http.StatusOK {
			t.Fatalf("invite: %d %s", rec.Code, rec.Body)
		}

		if host, _ := follower.Follow(); host != "127.0.0.1" {
			t.Fatalf("followed %q", host)
		}

		rec = httptest.NewRecorder()
		follower.postMultiroomFollow(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/api/multiroom/follow", strings.NewReader(`{"host":""}`)))

		if rec.Code != http.StatusOK {
			t.Fatalf("leave: %d %s", rec.Code, rec.Body)
		}
	}
}

// A reservation protects the leader while a join is pending, then expires if it is abandoned.
func TestListenReservationExpiresAndRestartLosesMarker(t *testing.T) {
	t.Parallel()

	leader := testServer()
	leader.peer.allowFollower = func(context.Context, string) {}
	leader.homeDir = t.TempDir()
	leader.log = slog.New(slog.DiscardHandler)
	token := strings.Repeat("a", 32)

	post := func(header string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/listen", nil)
		req.Header.Set(header, token)
		leader.postMultiroomListen(w, req)

		return w.Code
	}
	if code := post(listenReservationHeader); code != http.StatusNoContent || !leader.leads(t.Context()) {
		t.Fatalf("reserve returned %d or did not protect the leader", code)
	}

	leader.listenMu.Lock()
	leader.listenReservations[token] = time.Now().Add(-time.Second)
	leader.listenMu.Unlock()

	if leader.leads(t.Context()) {
		t.Fatal("abandoned reservation still protects the leader")
	}

	if code := post(listenCommitHeader); code != http.StatusConflict {
		t.Fatalf("expired commit: %d", code)
	}

	if code := post(listenReservationHeader); code != http.StatusNoContent {
		t.Fatalf("reserve: %d", code)
	}

	if code := post(listenCommitHeader); code != http.StatusNoContent {
		t.Fatalf("commit: %d", code)
	}

	if !leader.leads(t.Context()) {
		t.Fatal("committed follower not counted")
	}

	_, err := os.Stat(filepath.Join(leader.homeDir, "multiroom-leading"))
	if err != nil {
		t.Fatalf("committed follower left no leading marker: %v", err)
	}

	// A restart loses the asks and the reservations; the marker on flash makes the start
	// of WatchLeader hold the role until the followers ask again, so no follow slips in.
	restarted := testServer()
	restarted.homeDir = leader.homeDir
	restarted.log = slog.New(slog.DiscardHandler)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	restarted.WatchLeader(ctx, time.Hour)

	if !restarted.leads(t.Context()) {
		t.Fatal("restarted leader does not hold its role until followers ask again")
	}

	rec := httptest.NewRecorder()
	restarted.postMultiroomFollow(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/multiroom/follow", strings.NewReader(`{"host":"10.0.1.126"}`)))

	if rec.Code != http.StatusConflict {
		t.Fatalf("follow right after restart returned %d", rec.Code)
	}

	// A tick within listenHold of an ask keeps the marker; one with no follower left removes it.
	restarted.unmarkIdleLeading()

	_, err = os.Stat(filepath.Join(leader.homeDir, "multiroom-leading"))
	if err != nil || !restarted.leadMarked.Load() {
		t.Fatalf("leader with a fresh ask lost its marker: %v", err)
	}

	restarted.listenMu.Lock()
	for addr := range restarted.listenFrom {
		restarted.listenFrom[addr] = time.Now().Add(-listenHold)
	}
	restarted.listenMu.Unlock()
	restarted.unmarkIdleLeading()

	_, err = os.Stat(filepath.Join(leader.homeDir, "multiroom-leading"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("idle leader kept its marker: %v", err)
	}
}

// A speaker that led nobody before its restart may follow at once.
func TestRestartWithoutLeadingMarkerFollowsAtOnce(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.log = slog.New(slog.DiscardHandler)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	srv.WatchLeader(ctx, time.Hour)

	rec := httptest.NewRecorder()
	srv.postMultiroomFollow(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/multiroom/follow", strings.NewReader(`{"host":"10.0.1.126"}`)))

	if rec.Code != http.StatusOK {
		t.Fatalf("follow right after an unmarked restart returned %d: %s", rec.Code, rec.Body)
	}
}

// A follow whose commit fails still stands: the reservation and the next ask cover it.
func TestFollowStandsWhenCommitFails(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.peer.commitListen = func(context.Context, string, string) error { return context.DeadlineExceeded }
	srv.homeDir = t.TempDir()
	srv.log = slog.New(slog.DiscardHandler)

	rec := httptest.NewRecorder()
	srv.postMultiroomFollow(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/multiroom/follow", strings.NewReader(`{"host":"10.0.1.126"}`)))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"committed":false`) {
		t.Fatalf("follow with a failed commit returned %d: %s", rec.Code, rec.Body)
	}

	if host, _ := srv.Follow(); host != "10.0.1.126" {
		t.Fatalf("followed %q", host)
	}
}

// A leader from before reservations is asked the old way, with no commit to follow.
func TestReserveListenFallsBackForOldLeader(t *testing.T) {
	t.Parallel()

	var listens atomic.Int32

	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/multiroom/listen" {
			http.NotFound(w, r)

			return
		}

		listens.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer old.Close()

	srv := testServer()
	srv.peer.port = old.URL[strings.LastIndex(old.URL, ":")+1:]

	token, err := srv.reserveListen(t.Context(), "127.0.0.1")
	if err != nil || token != "" || listens.Load() != 1 {
		t.Fatalf("token %q, err %v, listens %d", token, err, listens.Load())
	}
}

// A leader counts as leading from the moment a follower's ask arrives, while the firewall
// rule for that follower is still being added.
func TestListenCountsBeforeTheFirewallRule(t *testing.T) {
	t.Parallel()

	leader := testServer()
	leader.homeDir = t.TempDir()
	leader.log = slog.New(slog.DiscardHandler)

	ledDuringAllow := false
	leader.peer.allowFollower = func(ctx context.Context, _ string) { ledDuringAllow = leader.leads(ctx) }

	listen := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/listen", nil)
	listen.RemoteAddr = "192.168.1.9:51000"
	leader.postMultiroomListen(httptest.NewRecorder(), listen)

	if !ledDuringAllow {
		t.Fatal("the leader did not count as leading while the follower's firewall rule was added")
	}
}

// A speaker refuses to follow one that itself follows: no chains, and no loop when the
// other one follows this speaker.
func TestFollowRefusedWhenTheTargetFollows(t *testing.T) {
	t.Parallel()

	targetDir := t.TempDir()
	target := testServer()
	target.homeDir = targetDir
	target.log = slog.New(slog.DiscardHandler)

	srv := httptest.NewServer(target.Handler())
	defer srv.Close()

	follower := testServer()
	follower.peer.role = nil
	follower.peer.port = srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	follower.homeDir = t.TempDir()
	post := func() int {
		w := httptest.NewRecorder()
		follower.postMultiroomFollow(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/api/multiroom/follow", strings.NewReader(`{"host":"127.0.0.1"}`)))

		return w.Code
	}

	leaderFile := filepath.Join(targetDir, "multiroom-server")

	err := os.WriteFile(leaderFile, []byte("10.0.0.9\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if code := post(); code != http.StatusConflict {
		t.Fatalf("follow of a follower returned %d, want 409", code)
	}

	err = os.Remove(leaderFile)
	if err != nil {
		t.Fatal(err)
	}

	if code := post(); code != http.StatusOK {
		t.Fatalf("follow of a leader returned %d, want 200", code)
	}
}

// A follower that invites another speaker hands over its own leader's address and id, so
// the group stays one hop deep and the invited speaker can find that leader again
// after it is renumbered. An unknown leader id is left out, never replaced by the
// follower's own. It does not count that speaker as its own listener.
func TestInviteFromFollowerPassesTheLeader(t *testing.T) {
	t.Parallel()

	var body string

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)

		writeJSON(w, http.StatusOK, map[string]string{})
	}))
	defer other.Close()

	dir := t.TempDir()
	// A follower leads nothing: its anchor stays parked.
	srv := testServer()
	srv.homeDir = dir
	srv.selfAddress = func(context.Context) string { return "10.0.0.1" }
	srv.wantAnchor = func() { t.Error("a follower's invite started its anchor") }
	srv.peer.allowFollower = func(context.Context, string) {
		t.Error("a follower opened its stream port to the speaker it sent to its leader")
	}
	invite := func() map[string]string {
		t.Helper()

		rec := httptest.NewRecorder()
		srv.postMultiroomInvite(
			rec,
			httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/invite",
				strings.NewReader(`{"ip":"`+strings.TrimPrefix(other.URL, "http://")+`"}`)),
		)

		var sent map[string]string
		if rec.Code != http.StatusOK || json.Unmarshal([]byte(body), &sent) != nil {
			t.Fatalf("invite %d, sent %q", rec.Code, body)
		}

		return sent
	}

	err := srv.setFollow("10.0.0.9", "leader-B")
	if err != nil {
		t.Fatal(err)
	}

	sent := invite()
	if sent["host"] != "10.0.0.9" || sent["id"] != "leader-B" {
		t.Fatalf("sent %v, want leader-B at 10.0.0.9", sent)
	}

	// The invited speaker follows leader-B, not this follower, which leads nobody: counted
	// as a listener here, it made this follower refuse every follow for listenHold with
	// "this speaker leads a group".
	if srv.leads(t.Context()) || srv.leadingMarked() {
		t.Fatal("the follower counts as leading the speaker it sent to its leader")
	}

	// The invited speaker stores that pair and finds leader-B, not this follower, at its
	// new address.
	follower := testServer()
	follower.homeDir = t.TempDir()
	follower.log = quiet()

	err = follower.setFollow(sent["host"], sent["id"])
	if err != nil {
		t.Fatal(err)
	}

	follower.peer.reachable = func(_ context.Context, host string) bool { return host != "10.0.0.9" }

	follower.SetDevice(Device{
		ID:           "leader-B",
		IP:           "10.0.0.20",
		Name:         "",
		Model:        "",
		Firmware:     "",
		Port:         0,
		Departure:    false,
		Capabilities: nil,
	})
	follower.SetDevice(Device{
		ID:           "follower-A",
		IP:           "10.0.0.1",
		Name:         "",
		Model:        "",
		Firmware:     "",
		Port:         0,
		Departure:    false,
		Capabilities: nil,
	})
	follower.checkLeader(context.Background(), 0)

	if host, id := follower.Follow(); host != "10.0.0.20" || id != "leader-B" {
		t.Fatalf("invited speaker follows %s/%s, want leader-B at 10.0.0.20", host, id)
	}

	err = srv.setFollow("10.0.0.9", "")
	if err != nil {
		t.Fatal(err)
	}

	if sent := invite(); sent["host"] != "10.0.0.9" || sent["id"] != "" {
		t.Fatalf("sent %v, want the leader's address without an id", sent)
	}
}

// A WatchLeader check that was slow to decide never undoes what the user chose meanwhile:
// a new leader or leaving the group. The failure count starts over with a new leader.
func TestStaleLeaderCheckLeavesANewFollowAlone(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, change := range []struct{ name, host, id string }{
		{"new leader", "10.0.1.2", "leader-2"},
		{"left the group", "", ""},
	} {
		t.Run(change.name, func(t *testing.T) {
			t.Parallel()

			var sources []string

			kicks := 0

			srv := testServer()
			srv.peer.now = peerSilent
			srv.homeDir = t.TempDir()
			srv.log = quiet()
			srv.restartSnapclient = func() { kicks++ }
			srv.selectSource = func(_ context.Context, source string) error {
				sources = append(sources, source)

				return nil
			}

			err := srv.setFollow("10.0.1.1", "leader-1")
			if err != nil {
				t.Fatal(err)
			}

			srv.peer.reachable = func(context.Context, string) bool { return true }

			srv.checkLeader(ctx, 0) // binds the count to leader-1

			entered, release := make(chan struct{}), make(chan bool)
			srv.peer.reachable = func(context.Context, string) bool {
				entered <- struct{}{}

				return <-release
			}

			done := make(chan int)
			go func() { done <- srv.checkLeader(ctx, multiroom.LeaderGiveUp-1) }()

			<-entered

			err = srv.setFollow(change.host, change.id)
			if err != nil {
				t.Fatal(err)
			}

			release <- false

			<-done

			if host, id := srv.Follow(); host != change.host || id != change.id {
				t.Fatalf("follow = %s/%s, want %s/%s", host, id, change.host, change.id)
			}

			if len(sources) != 0 || kicks != 0 {
				t.Fatalf("stale check acted: sources=%v kicks=%d", sources, kicks)
			}
		})
	}

	t.Run("count starts over", func(t *testing.T) {
		t.Parallel()

		srv := testServer()
		srv.homeDir = t.TempDir()
		srv.log = quiet()
		srv.peer.now = peerSilent
		srv.peer.reachable = func(context.Context, string) bool { return false }

		err := srv.setFollow("10.0.1.1", "leader-1")
		if err != nil {
			t.Fatal(err)
		}

		if fails := srv.checkLeader(ctx, 0); fails != 1 {
			t.Fatalf("fails = %d after one failed check, want 1", fails)
		}

		err = srv.setFollow("10.0.1.2", "leader-2")
		if err != nil {
			t.Fatal(err)
		}

		if fails := srv.checkLeader(ctx, multiroom.LeaderGiveUp-1); fails != 1 {
			t.Fatalf("fails = %d after a new leader, want 1", fails)
		}

		if host, _ := srv.Follow(); host != "10.0.1.2" {
			t.Fatal("left the new leader after one failed check")
		}
	})
}

// A leader whose snapserver keeps crashing but whose API answers keeps its follower: on
// 2026-12-03 the follower went to standby after five minutes of a snapserver in backoff.
func TestFollowerKeepsALeaderWhoseAPIAnswers(t *testing.T) {
	t.Parallel()

	var sources []string

	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.log = quiet()
	srv.restartSnapclient = func() {}
	srv.selectSource = func(_ context.Context, source string) error {
		sources = append(sources, source)

		return nil
	}

	srv.peer.reachable = func(context.Context, string) bool { return false }
	srv.peer.now = func(context.Context, string) (speaker.NowPlaying, bool) {
		var playing speaker.NowPlaying

		playing.Source = "TUNEIN"

		return playing, true
	}

	err := srv.setFollow("10.0.1.10", "leader-1")
	if err != nil {
		t.Fatal(err)
	}

	fails := 0
	for range 2 * multiroom.LeaderGiveUp {
		fails = srv.checkLeader(context.Background(), fails)
	}

	if host, _ := srv.Follow(); host != "10.0.1.10" || len(sources) != 0 || fails != 0 {
		t.Fatalf("left a leader that answers: following %q, sources %v, fails %d", host, sources, fails)
	}

	// The registry places the leader elsewhere, where it does not answer: whoever answers
	// at the old address is another speaker, and the follow is let go as before.
	srv.SetDevice(Device{
		ID:           "leader-1",
		IP:           "10.0.1.20",
		Name:         "",
		Model:        "",
		Firmware:     "",
		Port:         0,
		Departure:    false,
		Capabilities: nil,
	})

	for range multiroom.LeaderGiveUp {
		fails = srv.checkLeader(context.Background(), fails)
	}

	if len(sources) != 1 || sources[0] != "STANDBY" {
		t.Fatalf("kept a leader the registry moved: sources %v", sources)
	}
}

// addressBackend is a speaker whose own LAN address is ip; "" is a speaker that lost its
// network.
type addressBackend struct {
	Backend

	ip *string
}

func (b addressBackend) Info(context.Context) (*speaker.Info, error) {
	var info speaker.Info

	info.IP = *b.ip

	return &info, nil
}

func (addressBackend) NowPlaying(context.Context) (*speaker.NowPlaying, error) {
	var playing speaker.NowPlaying

	playing.Source = multiroom.SourceMultiroom

	return &playing, nil
}

// A router that restarts, or Wi-Fi that is gone for a while, takes the follower's own
// address: it then reaches no speaker, and its leader is not gone. Counting those minutes
// as the leader's left the group after five, the follower in standby once the network was
// back and the leader playing alone.
func TestFollowerWithoutANetworkKeepsItsLeader(t *testing.T) {
	t.Parallel()

	var sources []string

	address := ""
	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.log = quiet()
	srv.backend = addressBackend{Backend: nil, ip: &address}
	srv.restartSnapclient = func() {}
	srv.selectSource = func(_ context.Context, source string) error {
		sources = append(sources, source)

		return nil
	}
	srv.peer.reachable = func(context.Context, string) bool { return false }
	srv.peer.now = func(context.Context, string) (speaker.NowPlaying, bool) { return speaker.NowPlaying{}, false }

	err := srv.setFollow("10.0.1.10", "leader-1")
	if err != nil {
		t.Fatal(err)
	}

	fails := 0
	for range 2 * multiroom.LeaderGiveUp {
		fails = srv.checkLeader(context.Background(), fails)
	}

	if host, _ := srv.Follow(); host != "10.0.1.10" || len(sources) != 0 {
		t.Fatalf("left its leader without a network of its own: following %q, sources %v", host, sources)
	}

	// Back on the network, a leader that does not answer is gone as before.
	address = "10.0.1.11"

	for range multiroom.LeaderGiveUp {
		fails = srv.checkLeader(context.Background(), fails)
	}

	if len(sources) != 1 || sources[0] != multiroom.SourceStandby {
		t.Fatalf("kept a leader gone while it had a network: sources %v", sources)
	}
}

// A follower that was off longer than its leader holds its ask does not count as one, so
// the leader may follow another speaker meanwhile. Back on, the follower kept that leader
// for good, silent on MULTIROOM: it now leaves a leader that says it follows another.
func TestFollowerLeavesALeaderThatFollowsAnother(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name      string
		reachable bool   // the leader's stream answers; else only its API
		follows   string // whom the leader says it follows
		answered  bool
		leaves    bool
	}{
		{"stream up, leader follows another", true, "10.0.1.30", true, true},
		{"API only, leader follows another", false, "10.0.1.30", true, true},
		{"leader follows nobody", true, "", true, false},
		{"leader does not say", true, "", false, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			var sources []string

			srv := testServer()
			srv.homeDir = t.TempDir()
			srv.log = quiet()
			srv.restartSnapclient = func() {}
			srv.selectSource = func(_ context.Context, source string) error {
				sources = append(sources, source)

				return nil
			}
			srv.peer.reachable = func(context.Context, string) bool { return row.reachable }
			srv.peer.now = func(context.Context, string) (speaker.NowPlaying, bool) {
				var playing speaker.NowPlaying

				playing.Source = "MULTIROOM"

				return playing, true
			}
			srv.peer.role = func(_ context.Context, host string) (string, bool) {
				if host != "10.0.1.10" {
					t.Errorf("asked %s whom it follows, want the leader", host)
				}

				return row.follows, row.answered
			}

			err := srv.setFollow("10.0.1.10", "leader-1")
			if err != nil {
				t.Fatal(err)
			}

			if fails := srv.checkLeader(t.Context(), 0); fails != 0 {
				t.Fatalf("fails = %d, want 0", fails)
			}

			host, _ := srv.Follow()
			if left := host == "" && slices.Equal(sources, []string{"STANDBY"}); left != row.leaves {
				t.Fatalf("following %q, sources %v; want left %v", host, sources, row.leaves)
			}
		})
	}
}

// A follower finds a renumbered leader by its device id, and lets a vanished one go after
// multiroom.LeaderGiveUp failed checks instead of sitting silent on MULTIROOM.
func TestFollowerFindsAMovedLeaderAndLeavesAGoneOne(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	kicks := 0

	var sources []string

	srv := testServer()
	srv.homeDir = dir
	srv.log = quiet()
	srv.restartSnapclient = func() { kicks++ }
	srv.selectSource = func(_ context.Context, source string) error {
		sources = append(sources, source)

		return nil
	}
	reachable := map[string]bool{}
	srv.peer.now = peerSilent
	srv.peer.reachable = func(_ context.Context, host string) bool { return reachable[host] }
	path := filepath.Join(dir, "multiroom-server")
	ctx := context.Background()

	err := srv.setFollow("10.0.1.10", "leader-1")
	if err != nil {
		t.Fatal(err)
	}

	reachable["10.0.1.10"] = true

	if f := srv.checkLeader(ctx, 3); f != 0 || kicks != 0 {
		t.Fatalf("reachable leader: fails=%d kicks=%d", f, kicks)
	}

	// Renumbered: the registry knows the id at a new address that answers.
	reachable["10.0.1.10"] = false

	srv.SetDevice(Device{
		ID:           "leader-1",
		IP:           "10.0.1.20",
		Name:         "",
		Model:        "",
		Firmware:     "",
		Port:         0,
		Departure:    false,
		Capabilities: nil,
	})

	reachable["10.0.1.20"] = true

	if f := srv.checkLeader(ctx, 0); f != 0 || kicks != 1 {
		t.Fatalf("moved leader: fails=%d kicks=%d", f, kicks)
	}

	if host, id := srv.Follow(); host != "10.0.1.20" || id != "leader-1" {
		t.Fatalf("following %s/%s, want leader-1 at the new address", host, id)
	}

	// Gone: count up, then leave.
	reachable["10.0.1.20"] = false

	fails := 0
	for range multiroom.LeaderGiveUp - 1 {
		fails = srv.checkLeader(ctx, fails)
	}

	if fails != multiroom.LeaderGiveUp-1 || len(sources) != 0 {
		t.Fatalf("left early: fails=%d sources=%v", fails, sources)
	}

	srv.checkLeader(ctx, fails)

	if len(sources) != 1 || sources[0] != "STANDBY" {
		t.Fatalf("sources = %v, want [STANDBY]", sources)
	}

	_, err = os.Stat(path)
	if !os.IsNotExist(err) {
		t.Errorf("follow survived leaving: %v", err)
	}
}

// After a renumbering another speaker can take the leader's old address. That one answers,
// so a follower that trusted any answer at the old address stayed with it for good, and
// its listen asks made the other speaker a leader. Where the speaker at host answers as
// another one, the registry's address is followed when the leader answers there; a
// registry that has not caught up does not take the follower from a leader at host.
func TestFollowerLeavesAnOldAddressAnotherSpeakerTook(t *testing.T) {
	t.Parallel()

	rows := []struct {
		name, host, registry string
		answers              []string
		other                bool // the speaker at host answers as another one
		want                 string
	}{
		{"speaker on the old address", "10.0.1.10", "10.0.1.20", []string{"10.0.1.10", "10.0.1.20"}, true, "10.0.1.20"},
		{"registry behind", "10.0.1.10", "10.0.1.20", []string{"10.0.1.10", "10.0.1.20"}, false, "10.0.1.10"},
		{"registry agrees", "10.0.1.10", "10.0.1.10", []string{"10.0.1.10"}, false, "10.0.1.10"},
		{"no answer at the new address", "10.0.1.10", "10.0.1.20", []string{"10.0.1.10"}, true, "10.0.1.10"},
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			kicks := 0

			srv := testServer()
			srv.homeDir = t.TempDir()
			srv.log = quiet()
			srv.restartSnapclient = func() { kicks++ }
			srv.selectSource = func(context.Context, string) error { return nil }
			srv.peer.now = peerSilent
			srv.peer.reachable = func(_ context.Context, host string) bool { return slices.Contains(row.answers, host) }
			srv.peerGone = func(dev Device) bool {
				if dev.IP != row.host || dev.ID != "leader-1" {
					t.Errorf("asked who answers at %s for %s, want the followed address", dev.IP, dev.ID)
				}

				return row.other
			}

			err := srv.setFollow(row.host, "leader-1")
			if err != nil {
				t.Fatal(err)
			}

			srv.SetDevice(Device{
				ID:           "leader-1",
				IP:           row.registry,
				Name:         "",
				Model:        "",
				Firmware:     "",
				Port:         0,
				Departure:    false,
				Capabilities: nil,
			})

			if fails := srv.checkLeader(t.Context(), 0); fails != 0 {
				t.Fatalf("fails = %d, want 0", fails)
			}

			host, id := srv.Follow()
			if host != row.want || id != "leader-1" {
				t.Fatalf("following %s/%s, want leader-1 at %s", host, id, row.want)
			}

			if moved := row.want != row.host; moved != (kicks == 1) || kicks > 1 {
				t.Fatalf("snapclient restarts = %d, moved %v", kicks, moved)
			}
		})
	}
}

// Whom a speaker follows is one write: a write cut short leaves the old leader's address
// and id or the new one's, never one leader's address with the other's id, which would
// later send the speaker back to the group it left. The id path is made a
// directory so a second write beside the address, as the speaker once did, fails right
// where a power cut would land.
func TestFollowIsOneWrite(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	srv := testServer()
	srv.homeDir = dir

	err := srv.setFollow("10.0.0.1", "leader-A")
	if err != nil {
		t.Fatal(err)
	}

	idPath := filepath.Join(dir, "multiroom-server.id")

	err = os.RemoveAll(idPath)
	if err != nil {
		t.Fatal(err)
	}

	err = os.MkdirAll(filepath.Join(idPath, "x"), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	_ = srv.setFollow("10.0.0.2", "leader-B")

	host, id := srv.Follow()
	if old, now := host == "10.0.0.1" && id == "leader-A", host == "10.0.0.2" && id == "leader-B"; !old && !now {
		t.Fatalf("follows %s/%s, a mix of two leaders", host, id)
	}
}

// The leader asks each follower how long its chain is and hands that to snapserver as
// the client's latency; a follower less than LatencyStep off is walked a step, one less
// than 3 ms off is left alone.
func TestLeaderSyncsFollowerLatency(t *testing.T) {
	t.Parallel()

	follower := testServer()
	follower.log = slog.New(slog.DiscardHandler)
	follower.AttachForTest(
		func(h *Attached) { h.Audio.Downstream = func() time.Duration { return 412 * time.Millisecond } },
	)

	srv := httptest.NewServer(follower.Handler())
	defer srv.Close()

	fake := &fakeMultiroom{
		statuses: nil,
		volumeID: "",
		volume:   snapcast.Volume{Percent: 0, Muted: false},
		groupID:  "",
		clients:  nil,
		latency:  nil,
	}
	leader := testServer()
	leader.peer.port = srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	leader.log = slog.New(slog.DiscardHandler)
	leader.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = fake, "local" })
	// Discovery sees the follower where it connects from: a speaker, so it is asked.
	leader.SetDevice(Device{
		ID: "st10", Name: "Werkkamer", IP: "127.0.0.1", Port: 0, Model: "", Firmware: "",
		Departure: false, Capabilities: nil,
	})

	client := func(id string, connected bool) snapcast.ClientInfo {
		var c snapcast.ClientInfo

		c.ID, c.Connected, c.Host.IP = id, connected, "127.0.0.1"

		return c
	}
	status := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{
		client("local", true), client("soundtap-st10", true), client("soundtap-gone", false),
	}}}}
	multiroom.SyncLatencies(context.Background(), leader.groupEnv(), status)

	if len(fake.latency) != 1 || fake.latency["soundtap-st10"] != 412 {
		t.Fatalf("latencies set = %v, want only st10 at 412", fake.latency)
	}

	fake.latency = nil
	status.Groups[0].Clients[1].Config.Latency = 405
	multiroom.SyncLatencies(context.Background(), leader.groupEnv(), status)

	if len(fake.latency) != 1 || fake.latency["soundtap-st10"] != 406 {
		t.Fatalf("a follower 7 ms off was not walked a step: %v", fake.latency)
	}

	fake.latency = nil
	status.Groups[0].Clients[1].Config.Latency = 410
	multiroom.SyncLatencies(context.Background(), leader.groupEnv(), status)

	if len(fake.latency) != 0 {
		t.Fatalf("a follower 2 ms off was moved: %v", fake.latency)
	}

	// The leader's delay holds whole 20 ms blocks; what it misses goes on every
	// follower's latency: 18 ms short of the target, so they play 18 ms earlier.
	leader.leaderTrim = func() time.Duration { return 18 * time.Millisecond }

	multiroom.SyncLatencies(context.Background(), leader.groupEnv(), status)

	if fake.latency["soundtap-st10"] != 430 {
		t.Fatalf("latencies set = %v, want st10 at 412 + 18", fake.latency)
	}
}

// A follower that joined from standby answers 0 until it has measured its chain. The leader
// set that, and the measured value 3 s later: the follower jumped about 400 ms and back, two
// hard syncs (2 January 2027). It keeps the latency it has until its chain is measured.
func TestLeaderKeepsLatencyOfUnmeasuredFollower(t *testing.T) {
	t.Parallel()

	follower := testServer()
	follower.log = slog.New(slog.DiscardHandler)
	follower.AttachForTest(func(h *Attached) { h.Audio.Downstream = func() time.Duration { return 0 } })

	srv := httptest.NewServer(follower.Handler())
	defer srv.Close()

	fake := &fakeMultiroom{
		statuses: nil,
		volumeID: "",
		volume:   snapcast.Volume{Percent: 0, Muted: false},
		groupID:  "",
		clients:  nil,
		latency:  nil,
	}
	leader := testServer()
	leader.peer.port = srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	leader.log = slog.New(slog.DiscardHandler)
	leader.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = fake, "local" })
	leader.SetDevice(Device{
		ID: "st300", Name: "Woonkamer", IP: "127.0.0.1", Port: 0, Model: "", Firmware: "",
		Departure: false, Capabilities: nil,
	})

	var client snapcast.ClientInfo

	client.ID, client.Connected, client.Host.IP, client.Config.Latency = "soundtap-st300", true, "127.0.0.1", 438
	status := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{client}}}}
	multiroom.SyncLatencies(context.Background(), leader.groupEnv(), status)

	if len(fake.latency) != 0 {
		t.Fatalf("latencies set = %v, want the 438 ms the follower has kept", fake.latency)
	}
}

// A follower follows its leader into standby without leaving the group, and back out of
// it when the leader plays again -- also when it rebooted and so came up in standby
// . A leader that does not answer is left to WatchLeader.
func TestFollowerFollowsTheLeadersPower(t *testing.T) {
	t.Parallel()

	srv, fakeSpeaker, _ := radioServer(t)
	srv.homeDir = t.TempDir()

	var sources []string

	srv.selectSource = func(ctx context.Context, source string) error {
		sources = append(sources, source)

		return fakeSpeaker.SetSource(ctx, source)
	}
	leader := struct{ on, ok bool }{true, true}
	srv.peer.now = func(context.Context, string) (speaker.NowPlaying, bool) {
		if leader.on {
			return speaker.NowPlaying{
				Source:     "TUNEIN",
				Track:      "",
				Artist:     "",
				Album:      "",
				Station:    "",
				StationID:  "",
				Location:   "",
				Art:        "",
				PlayStatus: "",
				CanSkip:    false,
				Failed:     false, FailReason: "",
				Unheard: false,
			}, leader.ok
		}

		return speaker.NowPlaying{
			Source:     "STANDBY",
			Track:      "",
			Artist:     "",
			Album:      "",
			Station:    "",
			StationID:  "",
			Location:   "",
			Art:        "",
			PlayStatus: "",
			CanSkip:    false,
			Failed:     false, FailReason: "",
			Unheard: false,
		}, leader.ok
	}
	ctx := context.Background()

	srv.syncLeaderPower(ctx)

	if len(sources) != 0 {
		t.Fatalf("not following, yet sources = %v", sources)
	}

	err := srv.setFollow("10.0.1.10", "leader-1")
	if err != nil {
		t.Fatal(err)
	}
	// Came up in standby while the leader plays: join.
	srv.syncLeaderPower(ctx)

	if len(sources) != 1 || sources[0] != "MULTIROOM" {
		t.Fatalf("sources = %v, want [MULTIROOM]", sources)
	}

	srv.syncLeaderPower(ctx)

	if len(sources) != 1 {
		t.Fatalf("joined twice: %v", sources)
	}
	// The leader goes to standby: so does the follower, marked as the group's own.
	leader.on = false

	srv.syncLeaderPower(ctx)

	if len(sources) != 2 || sources[1] != "STANDBY" || !srv.KeepFollow() || srv.KeepFollow() {
		t.Fatalf("sources = %v; keepFollow must be set once", sources)
	}

	if srv.followedHost() != "10.0.1.10" {
		t.Fatal("standby with the leader dropped the follow")
	}
	// An unreachable leader changes nothing here.
	leader.on, leader.ok = true, false

	srv.syncLeaderPower(ctx)

	if len(sources) != 2 {
		t.Fatalf("acted on an unreachable leader: %v", sources)
	}

	leader.ok = true

	srv.syncLeaderPower(ctx)

	if len(sources) != 3 || sources[2] != "MULTIROOM" {
		t.Fatalf("sources = %v, want MULTIROOM again", sources)
	}
}

// powerBackend is a speaker that is in standby or not.
type powerBackend struct {
	Backend

	standby atomic.Bool
}

func (b *powerBackend) NowPlaying(context.Context) (*speaker.NowPlaying, error) {
	if b.standby.Load() {
		return &speaker.NowPlaying{
			Source:     standbySource,
			Track:      "",
			Artist:     "",
			Album:      "",
			Station:    "",
			StationID:  "",
			Location:   "",
			Art:        "",
			PlayStatus: "",
			CanSkip:    false,
			Failed:     false, FailReason: "",
			Unheard: false,
		}, nil
	}

	return &speaker.NowPlaying{
		Source:     "TUNEIN",
		Track:      "",
		Artist:     "",
		Album:      "",
		Station:    "",
		StationID:  "",
		Location:   "",
		Art:        "",
		PlayStatus: "",
		CanSkip:    false,
		Failed:     false, FailReason: "",
		Unheard: false,
	}, nil
}

// countingMultiroom counts the snapserver status requests.
type countingMultiroom struct {
	fakeMultiroom

	asked atomic.Int32
}

func (c *countingMultiroom) GetStatus(ctx context.Context) (snapcast.Status, error) {
	c.asked.Add(1)

	return c.fakeMultiroom.GetStatus(ctx)
}

// In standby WatchMultiroom asks snapserver every multiroomStandbyEvery-th tick, and at
// once again after waking.
func TestWatchMultiroomSlowsDownInStandby(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		backend := &powerBackend{Backend: nil, standby: atomic.Bool{}}
		backend.standby.Store(true)

		fake := &countingMultiroom{
			fakeMultiroom: fakeMultiroom{
				statuses: []snapcast.Status{{Groups: nil}},
				volumeID: "",
				volume:   snapcast.Volume{Percent: 0, Muted: false},
				groupID:  "",
				clients:  nil,
				latency:  nil,
			},
			asked: atomic.Int32{},
		}
		srv := testServer()
		srv.backend = backend
		srv.log = slog.New(slog.DiscardHandler)
		srv.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = fake, "local" })
		srv.AttachForTest(func(h *Attached) { h.Audio.MultiroomActive = func(bool) {} })

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go srv.WatchMultiroom(ctx, 3*time.Second)

		time.Sleep(33*time.Second + time.Millisecond) // eleven ticks, 0 to 10
		synctest.Wait()

		if got := fake.asked.Load(); got != 3 {
			t.Fatalf("standby: %d status requests in eleven ticks, want 3", got)
		}

		backend.standby.Store(false)
		time.Sleep(3 * time.Second)
		synctest.Wait()

		if got := fake.asked.Load(); got != 4 {
			t.Fatalf("awake: %d status requests, want 4 (asked on the first tick)", got)
		}

		cancel()
	})
}

// A speaker refuses to follow itself: its own snapserver always answers, so the
// leader-gone watchdog would never let it go.
func TestFollowRefusesThisSpeakersOwnAddress(t *testing.T) {
	t.Parallel()

	own := ""

	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
				own = n.IP.String()

				break
			}
		}
	}

	for _, host := range []string{"127.0.0.1", "localhost", "169.254.1.1", own} {
		if host == "" {
			continue
		}

		srv := testServer()
		srv.peerNet.allowed = privatePeerIP
		srv.homeDir = t.TempDir()
		w := httptest.NewRecorder()
		srv.postMultiroomFollow(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/api/multiroom/follow", strings.NewReader(`{"host":"`+host+`"}`)))

		if w.Code != http.StatusBadRequest {
			t.Errorf("follow %q returned %d, want 400", host, w.Code)
		}
	}

	if pn := newPeerNet(); !pn.followTargetAllowed("192.168.1.10") || !pn.followTargetAllowed("keuken.local") {
		t.Error("another speaker's address was refused")
	}
}

// Nor may it follow its own mDNS name, the shared name or its name at the router.
func TestFollowRefusesThisSpeakersOwnName(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.mdns = fakeMDNS{}

	for _, host := range []string{"keuken.local", "Keuken.local.", "soundtap.local", "keuken"} {
		w := httptest.NewRecorder()
		srv.postMultiroomFollow(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
			strings.NewReader(`{"host":"`+host+`"}`)))

		if w.Code != http.StatusBadRequest {
			t.Errorf("follow %q returned %d, want 400", host, w.Code)
		}
	}

	if srv.ownName(t.Context(), "zolder.local") {
		t.Error("another speaker's name counts as this one's")
	}
}

// The room name, as a bare name, is the speaker's name at the router whatever avahi calls
// it: the follow refused every other own name and let this one through.
func TestFollowRefusesTheRoomName(t *testing.T) {
	t.Parallel()

	state := speakerstate.New()

	err := state.SetName(t.Context(), "Woon Kamer")
	if err != nil {
		t.Fatal(err)
	}

	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.mdns = fakeMDNS{}
	srv.backend = state
	// No name resolves: the refusals here are by name alone.
	srv.peer.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, errNoSuchHost }

	for _, host := range []string{"woon-kamer", "Woon-Kamer.", "woon-kamer.local"} {
		if _, code, _ := srv.followRefusal(t.Context(), host, ""); code != http.StatusBadRequest {
			t.Errorf("follow %q returned %d, want 400", host, code)
		}
	}

	state.DeviceID = "020000000001"

	for _, host := range []string{"020000000001", "soundtap-020000000001"} {
		if _, code, _ := srv.followRefusal(t.Context(), host, ""); code != http.StatusBadRequest {
			t.Errorf("follow %q returned %d, want 400", host, code)
		}
	}

	// Another speaker whose name only looks alike is a speaker to follow.
	for _, host := range []string{"woonkamer", "woonkamer.local", "zolder", "woon-kamer2"} {
		if _, code, _ := srv.followRefusal(t.Context(), host, ""); code == http.StatusBadRequest {
			t.Errorf("follow %q was refused as this speaker's own name", host)
		}
	}

	err = state.SetName(t.Context(), "Woonkamer")
	if err != nil {
		t.Fatal(err)
	}

	for _, host := range []string{"woonkamer", "Woonkamer.local"} {
		if _, code, _ := srv.followRefusal(t.Context(), host, ""); code != http.StatusBadRequest {
			t.Errorf("follow %q returned %d, want 400", host, code)
		}
	}

	if _, code, _ := srv.followRefusal(t.Context(), "woon-kamer", ""); code == http.StatusBadRequest {
		t.Error("follow woon-kamer was refused as this speaker's own name")
	}
}

// A DNS alias that resolves to one of its own addresses is the speaker too.
func TestFollowRefusesNameResolvingToOwnAddress(t *testing.T) {
	t.Parallel()

	own := ""

	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
				own = n.IP.String()

				break
			}
		}
	}

	if own == "" {
		t.Skip("no non-loopback address")
	}

	names := map[string][]netip.Addr{
		"alias.example":  {netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr(own)},
		"mapped.example": {netip.MustParseAddr("::ffff:" + own)},
		"lo.example":     {netip.MustParseAddr("::1")},
		"peer.example":   {netip.MustParseAddr("192.168.1.20")},
		"self.local":     {netip.MustParseAddr(own)}, // not looked up twice: its address is checked
	}
	srv := testServer()
	srv.homeDir = t.TempDir()
	srv.peer.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if a, ok := names[host]; ok {
			return a, nil
		}

		return nil, errNoSuchHost
	}

	for host, want := range map[string]int{
		"alias.example": 400, "mapped.example": 400, "lo.example": 400, "self.local": 400,
	} {
		if _, code, _ := srv.followRefusal(t.Context(), host, ""); code != want {
			t.Errorf("followRefusal(%q) = %d, want %d", host, code, want)
		}
	}

	if _, code, _ := srv.followRefusal(t.Context(), "peer.example", ""); code == http.StatusBadRequest {
		t.Error("a peer's name was refused")
	}
}

// Two speakers asked to follow each other at once both see "follows nobody" on the first
// look. The look after the write must catch the other's follow, or A->B->A is persisted.
func TestConcurrentReciprocalFollowDoesNotLoop(t *testing.T) {
	t.Parallel()

	first, second := testServer(), testServer()
	first.homeDir, second.homeDir = t.TempDir(), t.TempDir()

	var (
		looks      atomic.Int32
		bothLooked sync.WaitGroup
	)
	bothLooked.Add(2)

	role := func(_ context.Context, host string) (string, bool) {
		peer := first
		if host == "10.0.1.201" {
			peer = second
		}

		got := peer.followedHost()
		// The first look of each handler waits for the other's, so both read before either writes.
		if looks.Add(1) <= 2 {
			bothLooked.Done()
			bothLooked.Wait()
		}

		return got, true
	}
	first.peer.role, second.peer.role = role, role

	var wg sync.WaitGroup
	for _, testCase := range []struct {
		s    *Server
		host string
	}{{first, "10.0.1.201"}, {second, "10.0.1.200"}} {
		wg.Go(func() {
			testCase.s.postMultiroomFollow(
				httptest.NewRecorder(),
				httptest.NewRequestWithContext(t.Context(), http.MethodPost,
					"/api/multiroom/follow", strings.NewReader(`{"host":"`+testCase.host+`"}`)),
			)
		})
	}

	wg.Wait()

	if first.followedHost() != "" && second.followedHost() != "" {
		t.Errorf("A follows %q and B follows %q: a loop", first.followedHost(), second.followedHost())
	}
}

// groupFake is a snapcast whose group really changes: SetClients is slow, so two
// overlapping membership PUTs both read the group before either writes it.
type groupFake struct {
	fakeMultiroom

	mu      sync.Mutex
	members []string
}

func (f *groupFake) GetStatus(context.Context) (snapcast.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var status snapcast.Status

	status.Groups = []snapcast.Group{{ID: "g", Clients: nil}, {ID: "idle", Clients: nil}}

	for _, id := range []string{"local", "a", "b"} {
		var client snapcast.ClientInfo

		client.ID, client.Connected = id, true
		if slices.Contains(f.members, id) {
			status.Groups[0].Clients = append(status.Groups[0].Clients, client)
		} else {
			status.Groups[1].Clients = append(status.Groups[1].Clients, client)
		}
	}

	return status, nil
}

func (f *groupFake) SetClients(_ context.Context, _ string, clients []string) error {
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()

	f.members = append([]string(nil), clients...)
	f.mu.Unlock()

	return nil
}

func TestMultiroomOverlappingMembershipKeepsBothRooms(t *testing.T) {
	t.Parallel()

	fake := &groupFake{
		members: []string{"local"},
		fakeMultiroom: fakeMultiroom{
			statuses: nil,
			volumeID: "",
			volume:   snapcast.Volume{Percent: 0, Muted: false},
			groupID:  "",
			clients:  nil,
			latency:  nil,
		},
		mu: sync.Mutex{},
	}
	srv := testServer()
	srv.log = slog.New(slog.DiscardHandler)
	srv.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = fake, "local" })
	h := srv.Handler()

	var wg sync.WaitGroup
	for _, id := range []string{"a", "b"} {
		wg.Go(func() {
			multiroomRequest(t, h, http.MethodPut, "/api/multiroom/clients/"+id+"/membership", `{"member":true}`)
		})
	}

	wg.Wait()

	if len(fake.members) != 3 {
		t.Fatalf("group = %v, want local, a and b", fake.members)
	}
}

// The arbiter's leave runs after the source change that caused it. A follow written in
// between, to another leader or to the same one with MULTIROOM picked again, is the
// speaker's new group and survives the late leave; with nothing in between it ends.
func TestLateLeaveKeepsNewerFollow(t *testing.T) {
	t.Parallel()

	srv, fakeSpeaker, _ := radioServer(t)
	kicks := 0

	srv.restartSnapclient = func() { kicks++ }

	err := srv.setFollow("10.0.1.10", "leader-1")
	if err != nil {
		t.Fatal(err)
	}

	host, leaderID := srv.Follow() // what the arbiter reads when the source leaves MULTIROOM

	playStation(t, fakeSpeaker)

	err = srv.setFollow("10.0.1.11", "leader-2")
	if err != nil {
		t.Fatal(err)
	}

	srv.LeaveFollow(host, leaderID)

	if h, i := srv.Follow(); h != "10.0.1.11" || i != "leader-2" || kicks != 0 {
		t.Fatalf("follow = %q %q, kicks %d; the newer follow must survive", h, i, kicks)
	}

	host, leaderID = srv.Follow()

	err = fakeSpeaker.Select(context.Background(), sourceMultiroom, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}

	srv.LeaveFollow(host, leaderID)

	if h, _ := srv.Follow(); h != "10.0.1.11" || kicks != 0 {
		t.Fatalf("follow = %q, kicks %d; back on MULTIROOM, the follow must stay", h, kicks)
	}

	playStation(t, fakeSpeaker)
	srv.LeaveFollow(host, leaderID)

	if h, _ := srv.Follow(); h != "" || kicks != 1 {
		t.Fatalf("follow = %q, kicks %d; a leave with nothing newer must end the follow", h, kicks)
	}
}

// A host name that resolves to loopback passes the name check, so the dial itself refuses
// it: the invite is a POST from this process and would pass every loopbackOnly check.
func TestPeerDialRefusesLoopbackAliases(t *testing.T) {
	t.Parallel()

	transport := newPeerNet().transport.Clone()
	defer transport.CloseIdleConnections()

	// Only the name lookup is replaced; the dial is the peer transport's own, with its own Control.
	productionDial := transport.DialContext

	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("split peer address: %w", err)
		}

		if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
			address = net.JoinHostPort("127.0.0.1", port)
		}

		return productionDial(ctx, network, address)
	}

	client := &http.Client{Transport: transport}

	for _, target := range []string{"localhost.", "127.0.0.1:80", "LOCALHOST.:8090"} {
		req, _ := http.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"http://"+target+"/api/multiroom/follow",
			http.NoBody,
		)

		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}

		if !errors.Is(err, errPeerAddress) {
			t.Errorf("%s: err %v, want errPeerAddress", target, err)
		}
	}
}

// The host resolver is environment-dependent; its absence does not invalidate the policy test.
func TestPeerLoopbackResolverSmoke(t *testing.T) {
	t.Parallel()

	// The host's own resolver: TestMain puts one without network in net.DefaultResolver.
	addrs, err := new(net.Resolver).LookupIPAddr(t.Context(), "localhost.")
	if err != nil {
		t.Skipf("localhost resolver unavailable: %v", err)
	}

	if len(addrs) == 0 {
		t.Fatal("localhost resolved to no addresses")
	}

	for _, addr := range addrs {
		if !addr.IP.IsLoopback() {
			t.Errorf("localhost resolved to non-loopback %s", addr.IP)
		}
	}
}

// A follow puts the follower back in the leader's group, unmuted. snapserver remembers a
// client taken out of the group (membership false) in a group of its own and muted, and
// an invite used to leave it there, playing silence.
func TestFollowJoinsTheLeadersGroup(t *testing.T) {
	t.Parallel()

	status := snapcast.Status{Groups: []snapcast.Group{
		{ID: "lead-group", Clients: nil},
		{ID: "own-group", Clients: nil},
	}}
	client := func(id string, muted bool) snapcast.ClientInfo {
		var c snapcast.ClientInfo

		c.ID, c.Connected = id, true
		c.Config.Volume = snapcast.Volume{Percent: 40, Muted: muted}

		return c
	}
	status.Groups[0].Clients = []snapcast.ClientInfo{client("soundtap-LEAD", true)}
	status.Groups[1].Clients = []snapcast.ClientInfo{client("soundtap-WLA", true)}
	snap := &fakeMultiroom{
		statuses: []snapcast.Status{status},
		volumeID: "",
		volume:   snapcast.Volume{Percent: 0, Muted: false},
		groupID:  "",
		clients:  nil,
		latency:  nil,
	}
	leader := testServer()
	leader.homeDir = t.TempDir()
	leader.log = slog.New(slog.DiscardHandler)
	leader.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = snap, "soundtap-LEAD" })

	srv := httptest.NewServer(leader.Handler())
	defer srv.Close()

	follower := testServer()
	follower.peer.port = srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	follower.homeDir = t.TempDir()
	follower.log = slog.New(slog.DiscardHandler)
	follower.ReconfigureForTest(func(o *Options) {
		o.Multiroom.Backend, o.Multiroom.LocalID = &fakeMultiroom{
			statuses: []snapcast.Status{{Groups: []snapcast.Group{
				{ID: "g", Clients: []snapcast.ClientInfo{client("soundtap-WLA", false)}},
			}}},
			volumeID: "", volume: snapcast.Volume{Percent: 0, Muted: false}, groupID: "", clients: nil, latency: nil,
		}, "soundtap-WLA"
	})

	rec := httptest.NewRecorder()
	follower.postMultiroomFollow(
		rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/follow",
			strings.NewReader(`{"host":"127.0.0.1"}`)),
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("follow = %d %s", rec.Code, rec.Body)
	}

	follower.group.WaitPeers()

	if snap.groupID != "lead-group" || !slices.Equal(snap.clients, []string{"soundtap-LEAD", "soundtap-WLA"}) {
		t.Fatalf("leader's group %q = %v, want the follower in lead-group", snap.groupID, snap.clients)
	}

	if snap.volumeID != "soundtap-WLA" || snap.volume.Muted {
		t.Fatalf("follower volume %q %+v, want it unmuted", snap.volumeID, snap.volume)
	}
}

// A follower that reconnects on its own asks the leader's stream port open for its address.
func TestListenAllowsTheCallerAddress(t *testing.T) {
	t.Parallel()

	var got string

	srv := testServer()
	srv.peer.allowFollower = func(_ context.Context, host string) { got = host }
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/multiroom/listen", nil)
	r.RemoteAddr = "192.168.1.9:51000"
	w := httptest.NewRecorder()
	srv.postMultiroomListen(w, r)

	if w.Code != http.StatusNoContent || got != "192.168.1.9" {
		t.Fatalf("status %d, allowed %q", w.Code, got)
	}
}

// peerSilent is a peerNow for a leader whose API does not answer.
func peerSilent(context.Context, string) (speaker.NowPlaying, bool) {
	var none speaker.NowPlaying

	return none, false
}
