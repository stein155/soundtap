// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package outputs

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/raop"
)

// The receivers of the tests' network.
const (
	kitchen = "airplay-aabbccddeeff"
	study   = "airplay-001122334455"
)

var errNoRoute = errors.New("no route to host")

// written is one block a session got.
type written struct {
	value int16 // the sample in its middle
	bytes int
	lead  time.Duration
}

// fakeSession is a Session that keeps what it is given.
type fakeSession struct {
	mu      sync.Mutex
	writes  []written
	volumes []int
	done    chan struct{}
	closed  atomic.Bool
	hungUp  atomic.Bool
}

func (f *fakeSession) Write(pcm []byte, lead time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()

	middle := len(pcm) / 2 / raop.FrameBytes * raop.FrameBytes
	value := int16(binary.LittleEndian.Uint16(pcm[middle:]))
	f.writes = append(f.writes, written{value: value, bytes: len(pcm), lead: lead})
}

func (f *fakeSession) SetVolume(_ context.Context, percent int) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.volumes = append(f.volumes, percent)

	return nil
}

func (f *fakeSession) Done() <-chan struct{} { return f.done }

func (f *fakeSession) HungUp() bool { return f.hungUp.Load() }

func (f *fakeSession) Close() { f.closed.Store(true) }

func (f *fakeSession) taken() []written {
	f.mu.Lock()
	defer f.mu.Unlock()

	got := f.writes
	f.writes = nil

	return got
}

func (f *fakeSession) lastVolume() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.volumes) == 0 {
		return -1
	}

	return f.volumes[len(f.volumes)-1]
}

// world is everything around a Hub under test.
type world struct {
	mu        sync.Mutex
	now       time.Time
	sessions  []*fakeSession
	dialErr   error
	instances []mdns.Instance
	sound     atomic.Int64 // the leader's sound delay
	hold      atomic.Bool
	changes   atomic.Int32
}

func (w *world) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.now
}

func (w *world) advance(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.now = w.now.Add(d)
}

func (w *world) failDials(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.dialErr = err
}

func (w *world) dial(context.Context, raop.Receiver) (Session, error) { //nolint:ireturn // as Deps.Dial
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.dialErr != nil {
		return nil, w.dialErr
	}

	session := &fakeSession{done: make(chan struct{})}
	w.sessions = append(w.sessions, session)

	return session, nil
}

func (w *world) session(t *testing.T, index int) *fakeSession {
	t.Helper()

	var session *fakeSession

	eventually(t, func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()

		if len(w.sessions) > index {
			session = w.sessions[index]
		}

		return session != nil
	})

	return session
}

func eventually(t *testing.T, check func() bool) {
	t.Helper()

	for range 400 {
		if check() {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	t.Fatal("did not happen within 2 s")
}

func instance(mac, name, addr string, txt map[string]string) mdns.Instance {
	return mdns.Instance{Name: mac + "@" + name, Addr: netip.MustParseAddrPort(addr), TXT: txt}
}

// newHub is a hub at path whose network has a kitchen and a study receiver.
func newHub(t *testing.T, path string) (*Hub, *world) {
	t.Helper()

	env := &world{now: time.Unix(1_800_000_000, 0)}
	env.sound.Store(int64(time.Second))
	env.instances = []mdns.Instance{
		instance("AABBCCDDEEFF", "Kitchen", "192.168.1.20:7000", map[string]string{"et": "0,4"}),
		instance("001122334455", "Study", "192.168.1.21:5000", map[string]string{"et": "0,1"}),
	}

	hub := New(Deps{
		Path:       path,
		SoundDelay: func() time.Duration { return time.Duration(env.sound.Load()) },
		Hold:       env.hold.Load,
		Changed:    func() { env.changes.Add(1) },
		Scan: func(context.Context) ([]mdns.Instance, error) {
			env.mu.Lock()
			defer env.mu.Unlock()

			return env.instances, nil
		},
		Ours: func(addr netip.Addr) bool { return addr == netip.MustParseAddr("192.168.1.5") },
		Dial: env.dial,
		Now:  env.clock,
		Log:  slog.New(slog.DiscardHandler),
	})
	hub.scan(t.Context())

	return hub, env
}

// block is one block of the mix with every sample at value.
func block(value int16) []byte {
	pcm := make([]byte, audio.BlockBytes)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(value))
	}

	return pcm
}

func rowOf(t *testing.T, hub *Hub, output string) multiroom.Client {
	t.Helper()

	rows := hub.Rows()
	for i := range rows {
		if rows[i].ID == output {
			return rows[i]
		}
	}

	t.Fatalf("no row %s", output)

	return multiroom.Client{}
}

// playing switches id on and has its session open, with one block of sound in the ring.
func playing(t *testing.T, hub *Hub, env *world, index int) *fakeSession {
	t.Helper()

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	hub.TapMix(block(1))
	hub.keep(t.Context())

	session := env.session(t, index)

	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StatePlaying })

	return session
}

func TestReceiver(t *testing.T) {
	t.Parallel()

	hub, _ := newHub(t, "")
	open := map[string]string{"et": "0,1"}
	kitchenAt := func(addr string, txt map[string]string) mdns.Instance {
		return instance("AABBCCDDEEFF", "Kitchen", addr, txt)
	}

	cases := map[string]struct {
		inst mdns.Instance
		want bool
	}{
		"open":            {kitchenAt("192.168.1.20:7000", open), true},
		"link-local":      {kitchenAt("169.254.3.4:7000", open), true},
		"a soundtap":      {kitchenAt("192.168.1.20:7000", map[string]string{"et": "0,1", "am": soundTapModel}), false},
		"a known speaker": {kitchenAt("192.168.1.5:7000", open), false},
		"encrypted only":  {kitchenAt("192.168.1.20:7000", map[string]string{"et": "1"}), false},
		"no et record":    {kitchenAt("192.168.1.20:7000", nil), false},
		"password":        {kitchenAt("192.168.1.20:7000", map[string]string{"et": "0", "pw": "true"}), false},
		"on the internet": {kitchenAt("93.184.216.34:7000", open), false},
		"loopback":        {kitchenAt("127.0.0.1:7000", open), false},
		"no port":         {kitchenAt("192.168.1.20:0", open), false},
		"not a MAC":       {instance("AABBCCDDEEZZ", "Kitchen", "192.168.1.20:7000", open), false},
		"no name":         {instance("AABBCCDDEEFF", " \x07", "192.168.1.20:7000", open), false},
		"no @": {
			mdns.Instance{Name: "Kitchen", Addr: kitchenAt("192.168.1.20:7000", nil).Addr, TXT: open}, false,
		},
	}

	for name, tc := range cases {
		dev, ok := hub.receiver(&tc.inst)
		if ok != tc.want {
			t.Errorf("%s: usable %v, want %v", name, ok, tc.want)
		}

		if ok && (dev.ID != kitchen || dev.Kind != multiroom.KindAirPlay || dev.Percent != defaultPercent) {
			t.Errorf("%s: got %+v", name, dev)
		}
	}

	dev, _ := hub.receiver(&mdns.Instance{
		Name: "AABBCCDDEEFF@ Living room \u00e9\x00\x1b" + strings.Repeat("x", 2*nameMax),
		Addr: netip.MustParseAddrPort("192.168.1.20:7000"), TXT: map[string]string{"et": "0,4"},
	})
	if !strings.HasPrefix(dev.Name, "Living room \u00e9x") || len([]rune(dev.Name)) != nameMax || !dev.AuthSetup {
		t.Errorf("name %q auth-setup %v", dev.Name, dev.AuthSetup)
	}
}

func TestFoundRowsAndTheFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")
	hub, _ := newHub(t, path)

	rows := hub.Rows()
	if len(rows) != 2 || rows[0].ID != kitchen || rows[1].ID != study {
		t.Fatalf("rows %+v", rows)
	}

	if row := rows[0]; row.Member || !row.Connected || row.Percent != defaultPercent ||
		row.Kind != multiroom.KindAirPlay || row.IP != "192.168.1.20" || row.State != "" {
		t.Fatalf("found row %+v", row)
	}

	// Switching off what was never on keeps nothing.
	err := hub.SetMember(study, false)
	if err != nil || len(hub.devices) != 0 {
		t.Fatalf("off: err %v, kept %d", err, len(hub.devices))
	}

	for _, err := range []error{
		hub.SetMember(kitchen, true), hub.SetVolume(t.Context(), kitchen, 35, true), hub.SetDelay(kitchen, -120),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	err = hub.SetDelay(kitchen, MaxDelayMS+1)
	if !errors.Is(err, ErrDelay) {
		t.Fatalf("delay past the limit: %v", err)
	}

	err = hub.SetMember("airplay-ffffffffffff", true)
	if !errors.Is(err, multiroom.ErrNoClient) {
		t.Fatalf("unknown output: %v", err)
	}

	hub.keep(t.Context())

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != fileMode {
		t.Fatalf("file: %v %v", info, err)
	}

	again, env := newHub(t, path)
	env.instances = nil

	again.scan(t.Context())

	row := rowOf(t, again, kitchen)
	if !row.Member || row.Connected || row.Percent != 35 || !row.Muted || row.DelayMS != -120 ||
		row.State != StateIdle {
		t.Fatalf("row after a restart %+v", row)
	}

	if !again.Active() || !again.Has(kitchen) || again.Has(study) {
		t.Fatal("the kept output is on and the only one")
	}
}

func TestLoadKeepsOnlyWhatItWrote(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")

	err := os.WriteFile(path, []byte(`{"devices":[
		{"id":"airplay-000000000001","kind":"airplay","name":"A","addr":"192.168.1.30:7000","on":true,
		 "percent":300,"delayMs":-5000},
		{"id":"airplay-000000000001","kind":"airplay","name":"twice","on":true},
		{"id":"../etc","kind":"airplay","name":"B","on":true},
		{"id":"airplay-000000000002","kind":"cast","name":"C","on":true},
		{"id":"airplay-000000000003","kind":"airplay","name":"D","addr":"8.8.8.8:7000","on":true},
		{"id":"airplay-000000000004","kind":"airplay","name":"E","on":true},
		{"id":"airplay-000000000005","kind":"airplay","name":"F","on":true},
		{"id":"airplay-000000000006","kind":"airplay","name":"G","on":true}
	]}`), fileMode)
	if err != nil {
		t.Fatal(err)
	}

	hub, _ := newHub(t, path)
	if len(hub.devices) != 5 || hub.countOn() != MaxOn {
		t.Fatalf("kept %d, on %d", len(hub.devices), hub.countOn())
	}

	first := rowOf(t, hub, "airplay-000000000001")
	if first.Name != "A" || first.Percent != percentMax || first.DelayMS != -MaxDelayMS ||
		first.IP != "192.168.1.30" {
		t.Fatalf("first %+v", first)
	}

	if row := rowOf(t, hub, "airplay-000000000003"); row.IP != "" {
		t.Fatalf("an address outside the home was kept: %+v", row)
	}

	if rowOf(t, hub, "airplay-000000000006").Member {
		t.Fatal("a fifth output is on")
	}
}

func TestSessionOpensWithSoundAndRests(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")

	err := hub.SetVolume(t.Context(), kitchen, 30, false)
	if err != nil {
		t.Fatal(err)
	}

	err = hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())

	if state := rowOf(t, hub, kitchen).State; state != StateIdle || env.changes.Load() != 1 {
		t.Fatalf("state %q after %d changes", state, env.changes.Load())
	}
	// Silence opens nothing.
	hub.TapMix(block(0))
	hub.keep(t.Context())

	if state := rowOf(t, hub, kitchen).State; state != StateIdle {
		t.Fatalf("state %q on silence", state)
	}

	session := playing(t, hub, env, 0)
	if session.lastVolume() != 30 {
		t.Fatalf("volume %d before the first sound", session.lastVolume())
	}

	err = hub.SetVolume(t.Context(), kitchen, 30, true)
	if err != nil || session.lastVolume() != 0 {
		t.Fatalf("muted: %v, volume %d", err, session.lastVolume())
	}
	// The mix stops: the output is left free, and taken again with the next sound.
	env.advance(stallAfter + time.Second)
	hub.keep(t.Context())
	eventually(t, session.closed.Load)

	if state := rowOf(t, hub, kitchen).State; state != StateIdle {
		t.Fatalf("state %q after a stall", state)
	}

	hub.TapMix(block(1))
	hub.keep(t.Context())

	second := env.session(t, 1)
	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StatePlaying })
	// Two minutes of silence do the same.
	for range 3 {
		env.advance(silenceAfter / 2)
		hub.TapMix(block(0))
		hub.keep(t.Context())
	}

	eventually(t, second.closed.Load)
}

func TestSessionThatEndsSwitchesTheOutputOff(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)

	session.hungUp.Store(true)
	close(session.done)
	hub.keep(t.Context())

	row := rowOf(t, hub, kitchen)
	if row.Member || row.State != StateLost || hub.Active() || env.changes.Load() != 2 {
		t.Fatalf("row %+v, active %v, changes %d", row, hub.Active(), env.changes.Load())
	}
}

func TestSessionThatDropsIsTriedAgain(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)

	close(session.done) // the network, not the receiver
	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); !row.Member || row.State != StateUnreachable || !hub.Active() {
		t.Fatalf("row %+v, active %v", row, hub.Active())
	}

	hub.TapMix(block(1))
	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); row.State != StateUnreachable {
		t.Fatalf("dialled again at once: %q", row.State)
	}

	env.advance(retryAfter)
	hub.TapMix(block(1))
	hub.keep(t.Context())
	env.session(t, 1)
	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StatePlaying })
}

func TestSwitchingOnAgainKeepsTheSession(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); row.State != StatePlaying || session.closed.Load() {
		t.Fatalf("state %q, closed %v", row.State, session.closed.Load())
	}
}

func TestNothingFromBeforePlaysAgain(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	first := playing(t, hub, env, 0)

	for range 40 {
		hub.TapMix(block(7))
	}

	err := hub.SetMember(kitchen, false)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	eventually(t, first.closed.Load)
	// Switched on again later: the 40 blocks of before are still in the ring, and must
	// not be what the new session starts with.
	env.advance(10 * time.Minute)

	second := playing(t, hub, env, 1)

	for range 20 {
		hub.TapMix(block(9))
		hub.pump()
	}

	for _, got := range second.taken() {
		if got.value == 7 {
			t.Fatal("the new session played audio from before the switch-off")
		}
	}
}

func TestDialFailures(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")

	try := func(cause error) multiroom.Client {
		env.failDials(cause)

		err := hub.SetMember(kitchen, false) // off and on: a switch-on of one that is on changes nothing
		if err == nil {
			err = hub.SetMember(kitchen, true)
		}

		if err != nil {
			t.Fatal(err)
		}

		hub.keep(t.Context())
		hub.TapMix(block(1))
		hub.keep(t.Context())
		eventually(t, func() bool { return rowOf(t, hub, kitchen).State != StateConnecting })

		return rowOf(t, hub, kitchen)
	}

	if row := try(raop.ErrRefused); row.Member || row.State != StateRefused {
		t.Fatalf("refused: %+v", row)
	}

	if row := try(raop.ErrBusy); !row.Member || row.State != StateBusy {
		t.Fatalf("busy: %+v", row)
	}

	if row := try(errNoRoute); !row.Member || row.State != StateUnreachable {
		t.Fatalf("unreachable: %+v", row)
	}
	// Tried again after the pause, not before; and it is searched for meanwhile.
	env.failDials(nil)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	if state := rowOf(t, hub, kitchen).State; state != StateUnreachable {
		t.Fatalf("state %q before the pause is over", state)
	}

	env.advance(retryAfter)
	hub.TapMix(block(1))

	hub.mu.Lock()
	due := hub.scanDue(env.clock())
	hub.scanning = false
	hub.mu.Unlock()

	if !due {
		t.Fatal("an output that does not answer is not searched for")
	}

	hub.keep(t.Context())
	env.session(t, 0)
}

func TestLimitHoldAndForget(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	env.instances = nil

	for _, mac := range []string{"000000000001", "000000000002", "000000000003", "000000000004", "000000000005"} {
		room := instance(mac, "Room "+mac, "192.168.1.40:7000", map[string]string{"et": "0"})
		env.instances = append(env.instances, room)
	}

	hub.scan(t.Context())

	for _, id := range []string{
		"airplay-000000000001", "airplay-000000000002", "airplay-000000000003", "airplay-000000000004",
	} {
		err := hub.SetMember(id, true)
		if err != nil {
			t.Fatal(err)
		}
	}

	err := hub.SetMember("airplay-000000000005", true)
	if !errors.Is(err, ErrFull) {
		t.Fatalf("a fifth output: %v", err)
	}
	// A speaker that follows another passes nothing on.
	env.hold.Store(true)
	hub.keep(t.Context())
	hub.TapMix(block(1))

	if head, _, _ := hub.ring.flow(env.clock()); hub.Active() || head != 0 {
		t.Fatalf("held: active %v, %d blocks taken", hub.Active(), head)
	}

	env.hold.Store(false)
	hub.keep(t.Context())

	if !hub.Active() {
		t.Fatal("not active after the hold")
	}

	err = hub.Forget("airplay-000000000001")
	if !errors.Is(err, multiroom.ErrClientConnected) {
		t.Fatalf("forgetting an output that is there: %v", err)
	}

	env.instances = nil

	hub.scan(t.Context())

	err = hub.Forget("airplay-000000000001")
	if err != nil || hub.Has("airplay-000000000001") {
		t.Fatalf("forget: %v", err)
	}

	err = hub.Forget("airplay-000000000001")
	if !errors.Is(err, multiroom.ErrNoClient) {
		t.Fatalf("forgetting twice: %v", err)
	}
}

// values are the blocks a session got, by the value they were filled with.
func values(t *testing.T, got []written, lead time.Duration) []int16 {
	t.Helper()

	list := make([]int16, 0, len(got))

	for _, block := range got {
		// 960 frames at 48 kHz are 882 at 44.1 kHz.
		if block.bytes != 882*raop.FrameBytes || block.lead != lead {
			t.Fatalf("block of %d bytes with lead %v, want lead %v", block.bytes, block.lead, lead)
		}

		list = append(list, block.value)
	}

	return list
}

func TestDelayLine(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)
	next := int16(100)

	feed := func(count int) {
		for range count {
			hub.TapMix(block(next))
			hub.pump()

			next++
		}
	}
	// The leader sounds a block 1000 ms after the Mixer: held 12 blocks (240 ms), and
	// the receiver is told the rest, 760 ms.
	feed(40)

	got := values(t, session.taken(), 760*time.Millisecond)
	if len(got) != 29 || got[0] != 1 || got[1] != 100 || got[28] != 127 {
		t.Fatalf("got %d blocks: %v", len(got), got)
	}
	// A delay inside the band moves the lead only.
	err := hub.SetDelay(kitchen, 100)
	if err != nil {
		t.Fatal(err)
	}

	feed(1)

	if got = values(t, session.taken(), 860*time.Millisecond); len(got) != 1 || got[0] != 128 {
		t.Fatalf("after +100 ms: %v", got)
	}
	// Past it the hold moves to 22 blocks: the last blocks are played again.
	err = hub.SetDelay(kitchen, 200)
	if err != nil {
		t.Fatal(err)
	}

	feed(1)

	if got = values(t, session.taken(), 760*time.Millisecond); len(got) != 0 {
		t.Fatalf("right after +200 ms: %v", got)
	}

	feed(11)

	got = values(t, session.taken(), 760*time.Millisecond)
	if len(got) != 11 || got[0] != 120 || got[10] != 130 {
		t.Fatalf("after +200 ms: %v", got)
	}
	// A leader that sounds sooner than a receiver can follow: no hold, and the lead that is.
	err = hub.SetDelay(kitchen, 0)
	if err != nil {
		t.Fatal(err)
	}

	env.sound.Store(int64(300 * time.Millisecond))
	feed(2)

	if got = values(t, session.taken(), 300*time.Millisecond); len(got) != 1 || got[0] != 154 {
		t.Fatalf("at 300 ms: %v", got)
	}

	env.sound.Store(int64(100 * time.Millisecond))
	feed(1)

	if got = values(t, session.taken(), minLead); len(got) != 1 || got[0] != 155 {
		t.Fatalf("at 100 ms: %v", got)
	}
}
