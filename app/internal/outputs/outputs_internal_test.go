// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package outputs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/btout"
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
	err     error // why it ended, set before done is closed
	// keeps is what a Cast device says it keeps before it sounds a block; 0 is not said.
	keeps atomic.Int64
	// muted and mutedNews are what a Cast device says of its mute (Muted).
	muted, mutedNews atomic.Bool
	// latency is how long before it sounds an AirPlay receiver wants a block; 0 is
	// raop.Latency.
	latency atomic.Int64
}

func (f *fakeSession) Muted() (bool, bool) {
	news := f.mutedNews.Swap(false)

	return f.muted.Load(), news
}

func (f *fakeSession) Latency() time.Duration {
	if latency := time.Duration(f.latency.Load()); latency > 0 {
		return latency
	}

	return raop.Latency
}

func (f *fakeSession) Buffered() (time.Duration, bool) {
	keeps := time.Duration(f.keeps.Load())

	return keeps, keeps > 0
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

func (f *fakeSession) Err() error { return f.err }

func (f *fakeSession) Close() { f.closed.Store(true) }

// mute has the device say it was muted or unmuted.
func (f *fakeSession) mute(muted bool) {
	f.muted.Store(muted)
	f.mutedNews.Store(true)
}

func (f *fakeSession) volumesSet() []int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.volumes)
}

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
	casts     []mdns.Instance
	castErr   error
	sound     atomic.Int64 // the leader's sound delay
	hold      atomic.Bool
	changes   atomic.Int32
	scans     atomic.Int32    // mDNS searches, one per service type
	receivers []raop.Receiver // what the AirPlay dials were given
	dialGate  chan struct{}   // an AirPlay dial waits for it while it is set
	scanErr   error           // an AirPlay search fails with it
	// The Bluetooth side: what a search finds, the addresses paired, dialled and unpaired,
	// and what KeptBluetooth was told last. A pairing fails with pairErr, and waits for
	// pairGate while that is set.
	btFound  []btout.Found
	btErr    error
	btPairs  []string
	pairErr  error
	pairGate chan struct{}
	btDials  []string
	btForgot []string
	btKept   []string
	phone    atomic.Bool
	// speakers are the SoundTap speakers discovery knows, by address or device id.
	speakers []string
	// castLevels is the volume each Cast session was opened at; castMuted has the device
	// say it is muted when one opens.
	castLevels []int
	castMuted  bool
	// castGate holds a Cast dial until it is closed, while set.
	castGate chan struct{}
}

func (w *world) pairBluetooth(ctx context.Context, addr string) error {
	w.mu.Lock()
	w.btPairs = append(w.btPairs, addr)
	gate, err := w.pairGate, w.pairErr
	w.mu.Unlock()

	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return fmt.Errorf("pair: %w", ctx.Err())
		}
	}

	return err
}

//nolint:ireturn // as Deps.DialBluetooth
func (w *world) dialBluetooth(_ context.Context, addr string) (Session, error) {
	w.mu.Lock()
	w.btDials = append(w.btDials, addr)
	w.mu.Unlock()

	return w.open()
}

// ours is Deps.Ours: the test network's speaker at .5, and any speakers learns.
func (w *world) ours(addr netip.Addr, deviceID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	return addr == netip.MustParseAddr("192.168.1.5") || slices.Contains(w.speakers, addr.String()) ||
		deviceID != "" && slices.Contains(w.speakers, deviceID)
}

// learn has discovery know a speaker at an address or by its device id.
func (w *world) learn(speaker string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.speakers = append(w.speakers, speaker)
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

func (w *world) dial(_ context.Context, receiver raop.Receiver) (Session, error) { //nolint:ireturn // as Deps.Dial
	w.mu.Lock()
	w.receivers = append(w.receivers, receiver)
	gate := w.dialGate
	w.mu.Unlock()

	if gate != nil {
		<-gate
	}

	return w.open()
}

//nolint:ireturn // as Deps.DialCast
func (w *world) dialCast(_ context.Context, _ netip.AddrPort, percent int) (Session, error) {
	w.mu.Lock()
	w.castLevels = append(w.castLevels, percent)
	muted, gate := w.castMuted || percent <= 0, w.castGate
	w.mu.Unlock()

	if gate != nil {
		<-gate
	}

	session, err := w.open()
	if err == nil {
		session.(*fakeSession).mute(muted)
	}

	return session, err
}

func (w *world) open() (Session, error) { //nolint:ireturn // as Deps.Dial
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

// newHub is a hub at path whose network has a kitchen and a study receiver, searched once.
func newHub(t *testing.T, path string) (*Hub, *world) {
	t.Helper()

	hub, env := newUnsearchedHub(t, path)
	hub.scan(t.Context())

	return hub, env
}

// newUnsearchedHub is newHub as soundtapd starts it: nothing has searched yet.
func newUnsearchedHub(t *testing.T, path string) (*Hub, *world) {
	t.Helper()

	env := &world{now: time.Unix(1_800_000_000, 0)}
	env.sound.Store(int64(time.Second))
	env.instances = []mdns.Instance{
		instance("AABBCCDDEEFF", "Kitchen", "192.168.1.20:7000", map[string]string{"et": "0,4"}),
		instance("001122334455", "Study", "192.168.1.21:5000", map[string]string{"et": "0,1"}),
	}

	hub := New(Deps{
		Path:       path,
		OffAtStart: false,
		SoundDelay: func() time.Duration { return time.Duration(env.sound.Load()) },
		Hold:       env.hold.Load,
		Changed:    func() { env.changes.Add(1) },
		Scan: func(_ context.Context, serviceType string) ([]mdns.Instance, error) {
			env.scans.Add(1)
			env.mu.Lock()
			defer env.mu.Unlock()

			if serviceType == castService {
				return env.casts, env.castErr
			}

			return env.instances, env.scanErr
		},
		Ours:          env.ours,
		Dial:          env.dial,
		DialCast:      env.dialCast,
		DialBluetooth: env.dialBluetooth,
		PairBluetooth: env.pairBluetooth,
		ScanBluetooth: func(context.Context) ([]btout.Found, error) {
			env.mu.Lock()
			defer env.mu.Unlock()

			return env.btFound, env.btErr
		},
		ForgetBluetooth: func(_ context.Context, addr string) error {
			env.mu.Lock()
			defer env.mu.Unlock()

			env.btForgot = append(env.btForgot, addr)

			return nil
		},
		PhonePlays: env.phone.Load,
		KeptBluetooth: func(addrs []string) {
			env.mu.Lock()
			defer env.mu.Unlock()

			env.btKept = addrs
		},
		Now: env.clock,
		Log: slog.New(slog.DiscardHandler),
	})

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
	// After a rest a search runs first (checkAfter), then the call.
	eventually(t, func() bool {
		hub.keep(t.Context())

		env.mu.Lock()
		defer env.mu.Unlock()

		return len(env.sessions) > index
	})

	session := env.session(t, index)

	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StatePlaying })

	return session
}

func TestReceiver(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	env.learn("0242AC110005")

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
		"a known speaker's id at another address": {
			instance("0242AC110005", "Den", "192.168.1.40:7000", open), false,
		},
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

	// The features word, low 32 bits then high: transient pairing (bit 48) and PTP (bit 41)
	// make an AirPlay 2 receiver; anything else plays classic AirPlay.
	for word, want := range map[string]bool{
		"0x401C4A00,0x10340": true,
		"0x401c4a00,0x10200": true,
		"0x401C4A00,0x10000": false,
		"0x401C4A00,0x340":   false,
		"0x5A7FFFF7":         false,
		"0x401C4A00,0xZ0340": false,
		"401C4A00,10340":     false,
		"":                   false,
	} {
		dev, ok := hub.receiver(new(kitchenAt("192.168.1.20:7000", map[string]string{"et": "0,1", "ft": word})))
		if !ok || dev.AirPlay2 != want {
			t.Errorf("ft %q: usable %v, AirPlay 2 %v, want %v", word, ok, dev.AirPlay2, want)
		}
	}

	dev, _ := hub.receiver(&mdns.Instance{
		Name: "AABBCCDDEEFF@ Living room \u00e9\x00\x1b" + strings.Repeat("x", 2*multiroom.NameMax),
		Addr: netip.MustParseAddrPort("192.168.1.20:7000"), TXT: map[string]string{"et": "0,4"},
	})
	if !strings.HasPrefix(dev.Name, "Living room \u00e9x") || len([]rune(dev.Name)) != multiroom.NameMax ||
		!dev.AuthSetup {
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

// A kept AirPlay output plays the AirPlay its receiver announces, whatever the file says: a
// file from before the field reads as classic, and one written before a search found the
// receiver says classic too. An AirPlay 2-only receiver takes a classic session and stays
// silent. The search before the first call says which, and when that search fails or does
// not find the receiver, as while the Wi-Fi comes up, the next one a round later, while
// sound flows: a session or a call of the other kind is then replaced. A classic receiver
// keeps its session.
func TestKeptOutputPlaysTheAirPlayItsReceiverTakes(t *testing.T) {
	t.Parallel()

	const airPlay2, classic = "0x401C4A00,0x10340", "0x401C4A00,0x340"

	for name, test := range map[string]struct {
		field, ft string
		// The first search fails, or finds nothing; the call that goes out then is still
		// going when the next search comes back.
		failing, empty, calling bool
	}{
		"no field":                 {ft: airPlay2},
		"written as classic":       {field: `"airPlay2":false,`, ft: airPlay2},
		"found after a failed one": {ft: airPlay2, failing: true},
		"found while it calls":     {ft: airPlay2, failing: true, calling: true},
		"found after an empty one": {ft: airPlay2, empty: true},
		"classic receiver":         {field: `"airPlay2":false,`, ft: classic},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "outputs.json")

			err := os.WriteFile(path, []byte(`{"devices":[{"id":"`+kitchen+`","kind":"airplay","name":"Kitchen",`+
				`"addr":"192.168.1.20:7000","authSetup":true,`+test.field+`"on":true,"percent":30}]}`), fileMode)
			if err != nil {
				t.Fatal(err)
			}

			hub, env := newUnsearchedHub(t, path)
			dialGate := make(chan struct{})

			env.mu.Lock()
			env.instances[0].TXT["ft"] = test.ft

			if test.calling {
				env.dialGate = dialGate
			}

			if test.failing {
				env.scanErr = errNoRoute
			}

			found := env.instances
			if test.empty {
				env.instances = nil
			}
			env.mu.Unlock()

			hub.TapMix(block(1))
			hub.keep(t.Context())

			// The search before the first call.
			eventually(t, func() bool {
				hub.mu.Lock()
				defer hub.mu.Unlock()

				return env.scans.Load() >= 2 && !hub.scanning
			})

			if test.failing || test.empty {
				// The next one is due a round later, while sound still flows.
				env.mu.Lock()
				env.scanErr, env.instances = nil, found
				env.mu.Unlock()
				env.advance(scanEvery)
				eventually(t, func() bool {
					hub.TapMix(block(1))
					hub.keep(t.Context())
					hub.mu.Lock()
					defer hub.mu.Unlock()

					return env.scans.Load() >= 4 && !hub.scanning
				})
			}

			if test.calling {
				env.mu.Lock()
				env.dialGate = nil
				env.mu.Unlock()
				close(dialGate)
			}

			want := test.ft == airPlay2

			eventually(t, func() bool {
				hub.TapMix(block(1))
				hub.keep(t.Context())

				return rowOf(t, hub, kitchen).State == StatePlaying && hub.Devices()[0].AirPlay2 == want
			})

			// The sessions replaced are closed on a goroutine of their own.
			eventually(t, func() bool {
				env.mu.Lock()
				defer env.mu.Unlock()

				for i := range len(env.sessions) - 1 {
					if !env.sessions[i].closed.Load() {
						return false
					}
				}

				return true
			})

			env.mu.Lock()
			defer env.mu.Unlock()

			last := len(env.sessions) - 1
			if last < 0 || env.receivers[last].AirPlay2 != want || env.sessions[last].closed.Load() {
				t.Fatalf("dialled %+v: the session that plays is not the receiver's AirPlay", env.receivers)
			}

			if (test.failing || test.empty) && last == 0 {
				t.Fatalf("one call only: %+v", env.receivers)
			}

			if !want && last != 0 {
				t.Fatalf("a classic receiver was called again: %+v", env.receivers)
			}
		})
	}
}

// With OffAtStart an output switched on before starts off, its volume kept, and plays along
// once switched on again.
func TestOffAtStartSwitchesKeptOutputsOff(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")

	err := Write(path, []Device{{
		ID: kitchen, Kind: multiroom.KindAirPlay, Name: "Kitchen",
		Addr: netip.MustParseAddrPort("192.168.1.20:7000"), On: true, Percent: 35,
	}})
	if err != nil {
		t.Fatal(err)
	}

	hub := New(Deps{
		Path: path, OffAtStart: true, SoundDelay: func() time.Duration { return time.Second },
		Hold: func() bool { return false }, Changed: nil, Scan: nil, Ours: nil, Dial: nil, DialCast: nil,
		DialBluetooth: nil, PairBluetooth: nil, ScanBluetooth: nil, ForgetBluetooth: nil,
		PhonePlays: nil, KeptBluetooth: nil, Now: nil, Log: slog.New(slog.DiscardHandler),
	})

	row := rowOf(t, hub, kitchen)
	if row.Member || row.Percent != 35 || hub.Active() || hub.live.Load() {
		t.Fatalf("kept output at start %+v", row)
	}

	err = hub.SetMember(kitchen, true)
	if err != nil || !rowOf(t, hub, kitchen).Member {
		t.Fatalf("switched on again: %v", err)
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

	// The receiver has it from the start too: an AirPlay 2 one is given it before RECORD.
	env.mu.Lock()
	dialled := env.receivers[0].Volume
	env.mu.Unlock()

	if dialled != 30 {
		t.Fatalf("receiver dialled at volume %d", dialled)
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

// The log says why a session ended, the receiver's doing or the network's: "output lost"
// alone left an owner's report of an output that switched itself off unexplained.
func TestTheLogSaysWhyASessionEnded(t *testing.T) {
	t.Parallel()

	for _, hungUp := range []bool{true, false} {
		hub, env := newHub(t, "")
		logged := &lockedLog{}
		hub.deps.Log = slog.New(slog.NewTextHandler(logged, nil))
		session := playing(t, hub, env, 0)

		session.hungUp.Store(hungUp)
		session.err = fmt.Errorf("%w: LOAD_FAILED", errNoRoute)
		close(session.done)
		hub.keep(t.Context())

		if logged.count("LOAD_FAILED") != 1 {
			t.Fatalf("hung up %v: %s", hungUp, logged.out.String())
		}
	}
}

// A dial that comes back after soundtapd's shutdown began is hung up: closeAll has gone by and
// would not close it.
func TestDialAfterShutdownHangsUp(t *testing.T) {
	t.Parallel()

	hub, _ := newHub(t, "")

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	session := &fakeSession{done: make(chan struct{})}

	hub.dial(ctx, kitchen, func(context.Context) (Session, error) { return session, nil }, 3, time.Minute)

	eventually(t, session.closed.Load)

	if row := rowOf(t, hub, kitchen); row.State == StatePlaying {
		t.Fatalf("row %+v", row)
	}
}

// An output that does not answer is tried again, and meanwhile it does not count for the
// group's timing: the speaker's own sound is not delayed for it (owner, 2026-12-26: a
// device that was gone held the speaker about a second back). Not while it is called
// again either, or each call would move the speaker's sound twice. Once it answers it
// counts again.
func TestSessionThatDropsIsTriedAgain(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)
	changes := env.changes.Load()

	close(session.done) // the network, not the receiver
	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); !row.Member || row.State != StateUnreachable || hub.Active() ||
		env.changes.Load() != changes+1 {
		t.Fatalf("row %+v, active %v, %d changes", row, hub.Active(), env.changes.Load()-changes)
	}

	// It still takes the mix: a muted speaker goes on feeding it (audio.Mixer.SetTapWanted).
	if !hub.TakesMix() {
		t.Fatal("the hub stopped taking the mix for an output it calls again")
	}

	hub.TapMix(block(1))
	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); row.State != StateUnreachable {
		t.Fatalf("dialled again at once: %q", row.State)
	}
	// Called again, and it still does not answer.
	env.failDials(errNoRoute)
	env.advance(retryAfter)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	if hub.Active() {
		t.Fatal("an output that is called again after it dropped counts for the timing")
	}

	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StateUnreachable })
	hub.keep(t.Context())

	if hub.Active() || env.changes.Load() != changes+1 {
		t.Fatalf("still away: active %v, %d changes", hub.Active(), env.changes.Load()-changes)
	}
	// It answers.
	env.failDials(nil)
	env.advance(retryMost)
	hub.TapMix(block(1))
	hub.keep(t.Context())
	env.session(t, 1)
	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StatePlaying })
	hub.keep(t.Context())

	if !hub.Active() || env.changes.Load() != changes+2 {
		t.Fatalf("back: active %v, %d changes", hub.Active(), env.changes.Load()-changes)
	}
}

// An output that does not answer and is announced again is called at once, and still adds
// no delay while that call goes: if it fails, the speaker's sound would have moved twice
// for nothing.
func TestOutputFoundAgainCountsOnlyOnceItPlays(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)
	changes := env.changes.Load()

	close(session.done)
	hub.keep(t.Context())
	// Gone from mDNS, then announced again while it still does not answer.
	env.mu.Lock()
	saved := env.instances
	env.instances = nil
	env.mu.Unlock()
	hub.scan(t.Context())
	env.mu.Lock()
	env.instances = saved
	env.mu.Unlock()
	hub.scan(t.Context())

	env.failDials(errNoRoute)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	if hub.Active() {
		t.Fatal("an output found again counts for the timing before it plays")
	}

	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StateUnreachable })
	hub.keep(t.Context())

	if env.changes.Load() != changes+1 {
		t.Fatalf("%d changes, want only the drop", env.changes.Load()-changes)
	}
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
	due := hub.scanDue(env.clock(), true)
	hub.scanning = false
	hub.mu.Unlock()

	if !due {
		t.Fatal("an output that does not answer is not searched for")
	}

	hub.keep(t.Context())
	env.session(t, 0)
}

// An output that does not answer is searched for while the speaker plays, and not while it
// is silent or in standby: nothing calls it then, and the search went on every 10 s for as
// long as the output stayed switched on, through every night.
func TestUnreachableSearchedOnlyWhilePlaying(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	searched := func() {
		hub.keep(t.Context())
		eventually(t, func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()

			return !hub.scanning
		})
	}

	env.failDials(errNoRoute)
	hub.TapMix(block(1))
	hub.keep(t.Context())
	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StateUnreachable })

	// The mix stops: the speaker went to standby.
	env.advance(stallAfter)
	searched()

	before := env.scans.Load()

	for range 6 {
		env.advance(scanEvery)
		searched()
	}

	if n := env.scans.Load() - before; n != 0 {
		t.Fatalf("%d searches for an unreachable output while nothing plays", n)
	}

	// Sound again: it is called, and searched for once the call fails.
	hub.TapMix(block(1))
	hub.keep(t.Context())
	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StateUnreachable })
	hub.TapMix(block(1))
	searched()

	if env.scans.Load() == before {
		t.Fatal("an unreachable output is not searched for while the speaker plays")
	}
}

// An output that stays away while the speaker plays is searched for less and less often,
// up to once a minute: a search every 10 s went on for as long as the music played. One
// that comes back at another address is still found within that minute.
func TestUnreachableSearchedLessOften(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	env.mu.Lock()
	env.instances = env.instances[1:] // the kitchen is gone from the network
	env.mu.Unlock()
	env.failDials(errNoRoute)

	step := func() {
		env.advance(5 * time.Second)
		hub.TapMix(block(1))
		hub.keep(t.Context())
		eventually(t, func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()

			return !hub.scanning && !hub.devices[kitchen].dialing
		})
	}

	hub.TapMix(block(1))
	hub.keep(t.Context())
	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StateUnreachable })

	before := env.scans.Load()

	for range 120 { // 10 minutes
		step()
	}

	// Two searches each time: AirPlay and Cast.
	if n := (env.scans.Load() - before) / 2; n > 20 {
		t.Fatalf("%d searches in 10 minutes for an output that stays away", n)
	}

	env.mu.Lock()
	env.instances = append(env.instances,
		instance("AABBCCDDEEFF", "Kitchen", "192.168.1.30:7000", map[string]string{"et": "0,4"}))
	env.mu.Unlock()

	for range 13 { // a minute and a step
		step()
	}

	if row := rowOf(t, hub, kitchen); row.State != StateMoved {
		t.Fatalf("not found a minute after it came back: row %+v", row)
	}
}

// lockedLog is a log the dial goroutines may write to while the test reads it.
type lockedLog struct {
	mu  sync.Mutex
	out strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.out.Write(p) //nolint:wrapcheck // a strings.Builder does not fail
}

func (l *lockedLog) count(text string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return strings.Count(l.out.String(), text)
}

// An output left switched on that stays away (a TV that sleeps, headphones in a drawer) is
// called less and less often while the speaker plays, up to a cap, and the log says so once
// per outage, not at every call. Once it answers, a later outage starts from the short wait.
func TestAnOutputThatStaysAwayIsCalledLessOften(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	logged := &lockedLog{}
	hub.deps.Log = slog.New(slog.NewTextHandler(logged, nil))

	env.failDials(errNoRoute)

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	// call lets the next call happen and returns the wait it leaves before the one after.
	call := func() time.Duration {
		t.Helper()

		hub.mu.Lock()
		env.advance(max(hub.devices[kitchen].retry.Sub(env.clock()), 0))
		hub.mu.Unlock()

		hub.TapMix(block(1))
		hub.keep(t.Context())
		eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StateUnreachable })

		hub.mu.Lock()
		defer hub.mu.Unlock()

		return hub.devices[kitchen].retry.Sub(env.clock())
	}

	waits := make([]time.Duration, 0, 20)

	for i := range 20 {
		if i == 2 {
			hub.scan(t.Context()) // still listed: the pause goes on growing
		}

		waits = append(waits, call())
	}

	if waits[0] != retryAfter || waits[1] <= waits[0] || waits[2] <= waits[1] {
		t.Errorf("the wait did not grow: %v", waits[:4])
	}

	if last := waits[len(waits)-1]; last > 2*time.Minute || last < time.Minute {
		t.Errorf("after 20 calls the wait is %v, want between 1 and 2 min", last)
	}

	if n := logged.count("output does not answer"); n != 1 {
		t.Errorf("logged %d times for one outage", n)
	}

	// Gone from the network and back: called at once.
	env.mu.Lock()
	kept := env.instances
	env.instances = nil
	env.mu.Unlock()
	hub.scan(t.Context())
	env.mu.Lock()
	env.instances = kept
	env.mu.Unlock()
	hub.scan(t.Context())

	if wait := call(); wait != retryAfter {
		t.Errorf("back on the network, the wait is %v, want %v", wait, retryAfter)
	}

	// It answers: playing again, and the next outage starts from the short wait.
	env.failDials(nil)
	hub.mu.Lock()
	env.advance(hub.devices[kitchen].retry.Sub(env.clock()))
	hub.mu.Unlock()
	hub.TapMix(block(1))
	hub.keep(t.Context())

	session := env.session(t, 0)
	eventually(t, func() bool { return rowOf(t, hub, kitchen).State == StatePlaying })
	close(session.done)
	hub.keep(t.Context())

	hub.mu.Lock()
	wait := hub.devices[kitchen].retry.Sub(env.clock())
	hub.mu.Unlock()

	if wait != retryAfter {
		t.Errorf("after it played the wait is %v, want %v", wait, retryAfter)
	}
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

// A list opened again shows no device from the search of the last time it was open as
// there: that device may have left since. Only a kept output keeps its row meanwhile.
func TestListOpenedAgainShowsNoOldSearch(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	env.mu.Lock()
	env.instances = nil // the study has left since
	env.mu.Unlock()

	hub.Find()

	rows := hub.Rows()
	if len(rows) != 1 || rows[0].ID != kitchen || !rows[0].Connected {
		t.Fatalf("rows before the new search %+v", rows)
	}

	if hub.Has(study) {
		t.Fatal("the study from the old search can still be switched on")
	}

	// What a search finds while the list is open stands when the page asks again.
	env.mu.Lock()
	env.instances = []mdns.Instance{
		instance("001122334455", "Study", "192.168.1.21:5000", map[string]string{"et": "0,1"}),
	}
	env.mu.Unlock()

	hub.scan(t.Context())
	hub.Find()

	if !rowOf(t, hub, study).Connected {
		t.Fatal("the study found while the list is open is not there")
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

// TestDelayLineLongerLatency: an AirPlay receiver that wants its blocks longer ahead, as
// one timed by NTP does (1.5 s), is held that much less, and a leader too quick for it
// leaves it no hold at all.
func TestDelayLineLongerLatency(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)
	session.latency.Store(int64(1500 * time.Millisecond))

	next := int16(100)
	feed := func(count int) {
		for range count {
			hub.TapMix(block(next))
			hub.pump()

			next++
		}
	}
	// The leader sounds a block 2000 ms after the Mixer: held 25 blocks (500 ms), and the
	// receiver is told the rest, 1500 ms.
	env.sound.Store(int64(2 * time.Second))
	feed(40)

	if got := values(t, session.taken(), 1500*time.Millisecond); len(got) == 0 || got[len(got)-1] != 114 {
		t.Fatalf("at 2000 ms: %v", got)
	}
	// At 1000 ms nothing is held: the receiver is told the 1000 ms there are.
	env.sound.Store(int64(time.Second))
	feed(2)

	if got := values(t, session.taken(), time.Second); len(got) == 0 || got[len(got)-1] != 141 {
		t.Fatalf("at 1000 ms: %v", got)
	}
}

// The Cast device of the tests' network.
const den = "cast-0123456789abcdef0123456789abcdef"

func castInstance(id, name, addr string) mdns.Instance {
	return mdns.Instance{
		Name: "Device-" + id, Addr: netip.MustParseAddrPort(addr), TXT: map[string]string{"id": id, "fn": name},
	}
}

func TestCastDevice(t *testing.T) {
	t.Parallel()

	hub, _ := newHub(t, "")
	upper := "0123456789ABCDEF0123456789ABCDEF"

	cases := map[string]struct {
		inst mdns.Instance
		want bool
	}{
		"in the home":     {castInstance(upper, "Den", "192.168.1.30:8009"), true},
		"a group's UUID":  {castInstance("01234567-89ab-cdef-0123-456789abcdef", "Den", "192.168.1.30:8009"), true},
		"a known speaker": {castInstance(upper, "Den", "192.168.1.5:8009"), false},
		"on the internet": {castInstance(upper, "Den", "93.184.216.34:8009"), false},
		"no id":           {castInstance("", "Den", "192.168.1.30:8009"), false},
		"not an id":       {castInstance("../../etc/passwd", "Den", "192.168.1.30:8009"), false},
		"no name":         {castInstance(upper, "\x07", "192.168.1.30:8009"), false},
	}

	for name, tc := range cases {
		dev, ok := hub.castDevice(&tc.inst)
		if ok != tc.want {
			t.Errorf("%s: usable %v, want %v", name, ok, tc.want)
		}

		if ok && (dev.ID != den || dev.Kind != multiroom.KindCast || dev.Name != "Den" ||
			dev.Percent != defaultPercent) {
			t.Errorf("%s: got %+v", name, dev)
		}
	}
}

// A Cast device is listed next to the AirPlay receivers, and kept across a restart; one
// that is an AirPlay receiver too is listed once, as that.
func TestCastFoundOnceAndKept(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")
	hub, env := newHub(t, path)
	env.casts = []mdns.Instance{
		castInstance("0123456789abcdef0123456789abcdef", "Den", "192.168.1.30:8009"),
		castInstance("ffffffffffffffffffffffffffffffff", "Kitchen", "192.168.1.20:8009"),
	}

	hub.scan(t.Context())

	rows := hub.Rows()
	if len(rows) != 3 || rows[0].ID != den || rows[0].Kind != multiroom.KindCast || rows[0].IP != "192.168.1.30" {
		t.Fatalf("rows %+v", rows)
	}

	err := hub.SetMember(den, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())

	again, _ := newHub(t, path)
	if row := rowOf(t, again, den); !row.Member || row.Kind != multiroom.KindCast || row.State != StateIdle {
		t.Fatalf("row after a restart %+v", row)
	}
}

// A failed Cast search does not keep the AirPlay receivers from the list, nor take the
// Cast devices off it.
func TestCastSearchFails(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	env.casts = []mdns.Instance{castInstance("0123456789abcdef0123456789abcdef", "Den", "192.168.1.30:8009")}

	hub.scan(t.Context())

	env.mu.Lock()
	env.castErr = errNoRoute
	env.instances = append(env.instances,
		instance("AABBCCDDEE00", "Hall", "192.168.1.22:7000", map[string]string{"et": "0"}))
	env.mu.Unlock()

	hub.scan(t.Context())

	if !hub.Has(den) || !hub.Has("airplay-aabbccddee00") {
		t.Fatalf("rows %+v", hub.Rows())
	}
}

// A device kept as a Cast device is not listed again when its AirPlay receiver shows up.
func TestKeptCastIsNotListedTwice(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	env.casts = []mdns.Instance{castInstance("0123456789abcdef0123456789abcdef", "Den", "192.168.1.30:8009")}

	hub.scan(t.Context())

	err := hub.SetMember(den, true)
	if err != nil {
		t.Fatal(err)
	}

	env.mu.Lock()
	env.instances = append(env.instances,
		instance("AABBCCDDEE00", "Den", "192.168.1.30:7000", map[string]string{"et": "0"}))
	env.mu.Unlock()

	hub.scan(t.Context())

	if rows := hub.Rows(); len(rows) != 3 || hub.Has("airplay-aabbccddee00") {
		t.Fatalf("rows %+v", rows)
	}
}

// A kept output does not follow its id to another address: anybody on the network can
// announce it. Next to its own announcement another is ignored; alone, the output is
// switched off and marked moved, and switching it on again takes the new address.
func TestKeptOutputDoesNotFollowItsID(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	spoof := instance("AABBCCDDEEFF", "Kitchen", "192.168.1.66:7000", map[string]string{"et": "0"})

	env.mu.Lock()
	env.instances = append(env.instances, spoof)
	env.mu.Unlock()

	hub.scan(t.Context())

	if row := rowOf(t, hub, kitchen); !row.Member || row.IP != "192.168.1.20" || row.State == StateMoved {
		t.Fatalf("next to its own announcement: %+v", row)
	}

	env.mu.Lock()
	env.instances = []mdns.Instance{spoof}
	env.mu.Unlock()

	hub.scan(t.Context())

	if row := rowOf(t, hub, kitchen); row.Member || row.IP != "192.168.1.20" || row.State != StateMoved {
		t.Fatalf("alone at another address: %+v", row)
	}

	err = hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	if row := rowOf(t, hub, kitchen); !row.Member || row.IP != "192.168.1.66" || row.State != StateIdle {
		t.Fatalf("switched on there: %+v", row)
	}
}

// dialled is how many sessions env has opened.
func (w *world) dialled() int {
	w.mu.Lock()
	defer w.mu.Unlock()

	return len(w.sessions)
}

// A router that restarted can hand a kept output's address to another device. After a rest
// the output is not called before a search, and one that finds another device at that
// address, and not the output, has it called nowhere: the other device, a TV say, would
// play what is meant for the output. Found at a new address, it is moved.
func TestOutputIsNotCalledAtAnAddressAnotherDeviceTook(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	_ = playing(t, hub, env, 0)

	// The sound rests, and the router restarts meanwhile: the study gets the kitchen's
	// address, while the kitchen is still off.
	env.advance(stallAfter + time.Second)
	hub.keep(t.Context())

	env.mu.Lock()
	env.instances = []mdns.Instance{
		instance("001122334455", "Study", "192.168.1.20:7000", map[string]string{"et": "0,1"}),
	}
	env.mu.Unlock()
	env.advance(checkAfter)

	hub.TapMix(block(1))
	hub.keep(t.Context())
	eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()

		return !hub.devices[kitchen].dialing
	})

	if n := env.dialled(); n != 1 {
		t.Fatalf("called before a search: %d sessions", n)
	}

	hub.scan(t.Context())
	hub.keep(t.Context())
	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); env.dialled() != 1 || !row.Member || row.State != StateUnreachable {
		t.Fatalf("%d sessions, row %+v", env.dialled(), row)
	}

	env.mu.Lock()
	env.instances = append(env.instances,
		instance("AABBCCDDEEFF", "Kitchen", "192.168.1.30:7000", map[string]string{"et": "0,4"}))
	env.mu.Unlock()
	hub.scan(t.Context())

	if row := rowOf(t, hub, kitchen); row.Member || row.State != StateMoved {
		t.Fatalf("found at its new address: row %+v", row)
	}
}

// A TV that is an AirPlay receiver and a Cast device at once, at a kept Cast device's
// address, has taken it too, although the list shows neither of its two.
func TestCastIsNotCalledWhereADeviceOfBothKindsIs(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	env.casts = []mdns.Instance{castInstance("0123456789abcdef0123456789abcdef", "Den", "192.168.1.30:8009")}

	hub.scan(t.Context())

	err := hub.SetMember(den, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	hub.TapMix(block(1))
	hub.keep(t.Context())
	_ = env.session(t, 0)
	// The call returns on its own goroutine: the stall below only ends a session the hub
	// holds.
	eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()

		return hub.devices[den].session != nil
	})

	env.advance(stallAfter + time.Second)
	hub.keep(t.Context())

	env.mu.Lock()
	env.instances = []mdns.Instance{
		instance("665544332211", "TV", "192.168.1.30:7000", map[string]string{"et": "0,1"}),
	}
	env.casts = []mdns.Instance{castInstance("fedcba9876543210fedcba9876543210", "TV", "192.168.1.30:8009")}
	env.mu.Unlock()
	env.advance(checkAfter)

	hub.TapMix(block(1))
	hub.keep(t.Context())
	hub.scan(t.Context())
	hub.keep(t.Context())
	eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()

		return !hub.devices[den].dialing
	})
	hub.keep(t.Context())

	if row := rowOf(t, hub, den); env.dialled() != 1 || !row.Member || row.State != StateUnreachable {
		t.Fatalf("%d sessions, row %+v", env.dialled(), row)
	}
}

// A search that finds another device at the address of an output that plays, and not the
// output, stops it there: it was called before the search could tell. One search alone does
// not: it may miss the output's record.
func TestPlayingOutputStopsWhenAnotherDeviceHasItsAddress(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)

	env.mu.Lock()
	env.instances = []mdns.Instance{
		instance("001122334455", "Study", "192.168.1.20:5000", map[string]string{"et": "0,1"}),
	}
	env.mu.Unlock()
	hub.scan(t.Context())
	hub.TapMix(block(1))
	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); row.State != StatePlaying {
		t.Fatalf("after one search: row %+v", row)
	}

	hub.scan(t.Context())

	eventually(t, session.closed.Load)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	if row := rowOf(t, hub, kitchen); env.dialled() != 1 || !row.Member || row.State != StateUnreachable {
		t.Fatalf("%d sessions, row %+v", env.dialled(), row)
	}
}

// A kept output that announces itself at its own address on another port is the same device:
// a Cast speaker group takes a new port when the device that leads it restarts or hosts the
// group again. It stays on and plays at the new port, in whichever order the announcements
// come, where an announcement only another address carries still counts as moved.
func TestKeptOutputFollowsANewPortAtItsAddress(t *testing.T) {
	t.Parallel()

	group := "0123456789abcdef0123456789abcdef"
	output := "cast-" + group
	own := castInstance(group, "Downstairs", "192.168.1.30:32211")
	other := castInstance(group, "Downstairs", "192.168.1.66:8009")

	for name, casts := range map[string][]mdns.Instance{
		"other first": {other, own},
		"own first":   {own, other},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hub, env := newHub(t, "")
			env.casts = []mdns.Instance{castInstance(group, "Downstairs", "192.168.1.30:32187")}

			hub.scan(t.Context())

			err := hub.SetMember(output, true)
			if err != nil {
				t.Fatal(err)
			}

			env.mu.Lock()
			env.casts = casts
			env.mu.Unlock()

			hub.scan(t.Context())

			if row := rowOf(t, hub, output); !row.Member || row.State == StateMoved || row.IP != "192.168.1.30" {
				t.Fatalf("at a new port of its own address: %+v", row)
			}

			if got := hub.Devices()[0].Addr.Port(); got != 32211 {
				t.Fatalf("dialled at port %d, want 32211", got)
			}
		})
	}
}

// A Cast device gets the mix as it is, from the newest block: it keeps seconds of its own,
// and its row says it plays late. Once it says it keeps less than the leader's delay, the
// rest is held back here, and it plays with the group.
func TestCastPlaysLateUntilItsBufferAllows(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	env.casts = []mdns.Instance{castInstance("0123456789abcdef0123456789abcdef", "Den", "192.168.1.30:8009")}

	hub.scan(t.Context())

	err := hub.SetMember(den, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	hub.TapMix(block(1))
	hub.keep(t.Context())

	session := env.session(t, 0)

	eventually(t, func() bool { return rowOf(t, hub, den).State == StateLate })

	next := int16(100)
	feed := func(count int) []int16 {
		for range count {
			hub.TapMix(block(next))
			hub.pump()

			next++
		}

		got := session.taken()
		list := make([]int16, 0, len(got))

		for _, block := range got {
			if block.bytes != audio.BlockBytes {
				t.Fatalf("a block of %d bytes: converted", block.bytes)
			}

			list = append(list, block.value)
		}

		return list
	}

	// Nothing is held back: each block goes as the next comes in.
	if got := feed(40); len(got) != 39 || got[0] != 101 || got[38] != 139 {
		t.Fatalf("not from the newest block: %v", got)
	}
	// It keeps 400 ms: the 1000 ms of the leader leave 600 ms, 30 blocks, to hold back.
	session.keeps.Store(int64(400 * time.Millisecond))

	if got := feed(1); len(got) != 0 {
		t.Fatalf("right after it said: %v", got)
	}

	if got := feed(30); len(got) != 30 || got[0] != 111 {
		t.Fatalf("held: %v", got)
	}

	hub.keep(t.Context())

	if state := rowOf(t, hub, den).State; state != StatePlaying {
		t.Fatalf("state %q in time", state)
	}
	// It keeps 3 s: nothing to hold back, and 2 s late.
	session.keeps.Store(int64(3 * time.Second))
	feed(1)
	hub.keep(t.Context())

	if state := rowOf(t, hub, den).State; state != StateLate {
		t.Fatalf("state %q 2 s late", state)
	}
}

// castPlays switches the Cast output den on, and has its session open.
func castPlays(t *testing.T, hub *Hub, env *world, index int) *fakeSession {
	t.Helper()

	err := hub.SetMember(den, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	hub.TapMix(block(1))
	hub.keep(t.Context())

	session := env.session(t, index)

	eventually(t, func() bool { return rowOf(t, hub, den).State == StateLate })

	return session
}

// A Cast device muted or unmuted on its own controls (its maker's app, a phone, a voice)
// has its row follow, and SoundTap does not undo it: not when a session starts, nor with a
// volume asked before the row showed it (owner, 2026-12-26).
func TestCastFollowsTheDevicesMute(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, filepath.Join(t.TempDir(), "outputs.json"))
	env.casts = []mdns.Instance{castInstance("0123456789abcdef0123456789abcdef", "Den", "192.168.1.30:8009")}
	env.castMuted = true

	hub.scan(t.Context())

	// Muted before the session: it opens at the row's level and stays muted.
	session := castPlays(t, hub, env, 0)
	hub.keep(t.Context())

	if !rowOf(t, hub, den).Muted || slices.ContainsFunc(session.volumesSet(), func(v int) bool { return v > 0 }) {
		t.Fatalf("muted %v, volumes %v", rowOf(t, hub, den).Muted, session.volumesSet())
	}

	// Unmuted on the device: followed.
	session.mute(false)
	hub.keep(t.Context())

	if rowOf(t, hub, den).Muted {
		t.Fatal("unmute not followed")
	}

	// Muted on the device, and a volume asked before the row showed it: the level is
	// kept, the mute stands.
	session.mute(true)

	err := hub.SetVolume(t.Context(), den, 40, false)
	if err != nil {
		t.Fatal(err)
	}

	if row := rowOf(t, hub, den); !row.Muted || row.Percent != 40 || session.lastVolume() != 0 {
		t.Fatalf("row %+v, volume %d", row, session.lastVolume())
	}

	// The slider's next step is the owner's, made with the row muted: it unmutes the device
	// and sends the level, as the row's mute button and the device's own app do.
	err = hub.SetVolume(t.Context(), den, 45, false)
	if err != nil {
		t.Fatal(err)
	}

	if row := rowOf(t, hub, den); row.Muted || row.Percent != 45 || session.lastVolume() != 45 {
		t.Fatalf("next step: row %+v, volume %d", row, session.lastVolume())
	}

	// Muted on the device again, unseen: the mute stands for the rest.
	session.mute(true)

	err = hub.SetVolume(t.Context(), den, 40, false)
	if err != nil {
		t.Fatal(err)
	}

	// The mute is kept in the file.
	hub.keep(t.Context())

	if devices := hub.Devices(); !devices[0].Muted {
		t.Fatalf("kept %+v", devices)
	}

	// Unmuted on the device while nothing plays: the next session leaves the mute to it.
	env.castMuted = false

	env.hold.Store(true)
	hub.keep(t.Context())
	env.hold.Store(false)
	hub.keep(t.Context())
	hub.TapMix(block(1))
	hub.keep(t.Context())

	env.session(t, 1)
	eventually(t, func() bool {
		hub.keep(t.Context())

		return !rowOf(t, hub, den).Muted
	})

	env.mu.Lock()
	levels := slices.Clone(env.castLevels)
	env.mu.Unlock()

	if !slices.Equal(levels, []int{20, 40}) {
		t.Fatalf("opened at %v", levels)
	}

	// Unmuted here: SoundTap's own choice from then on.
	err = hub.SetVolume(t.Context(), den, 40, true)
	if err != nil {
		t.Fatal(err)
	}

	err = hub.SetVolume(t.Context(), den, 30, false)
	if err != nil {
		t.Fatal(err)
	}

	if row := rowOf(t, hub, den); row.Muted || env.session(t, 1).lastVolume() != 30 {
		t.Fatalf("row %+v, volume %d", row, env.session(t, 1).lastVolume())
	}
}

// A mute asked while a Cast output connects is the owner's: the device the session opened
// unmuted is muted.
func TestCastMutedWhileConnecting(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	env.casts = []mdns.Instance{castInstance("0123456789abcdef0123456789abcdef", "Den", "192.168.1.30:8009")}
	env.castGate = make(chan struct{})

	hub.scan(t.Context())

	err := hub.SetMember(den, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	hub.TapMix(block(1))
	hub.keep(t.Context())

	eventually(t, func() bool {
		env.mu.Lock()
		defer env.mu.Unlock()

		return len(env.castLevels) == 1
	})

	err = hub.SetVolume(t.Context(), den, defaultPercent, true)
	if err != nil {
		t.Fatal(err)
	}

	close(env.castGate)

	session := env.session(t, 0)

	eventually(t, func() bool { return session.lastVolume() == 0 })
	hub.keep(t.Context())

	if !rowOf(t, hub, den).Muted {
		t.Fatal("the mute was lost")
	}
}

// A factory reset closes the hub before it removes outputs.json: a change after that, or one
// not saved yet, must not write the file back before the restart.
func TestClosedHubWritesNoFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")
	hub, _ := newHub(t, path)

	err := hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	err = hub.Close()
	if err != nil {
		t.Fatal(err)
	}

	_ = hub.SetDelay(kitchen, 40)
	hub.keep(t.Context())

	_, err = os.Stat(path)
	if !os.IsNotExist(err) {
		t.Errorf("a closed hub wrote %s: %v", path, err)
	}
}

// An outputs file that is there but cannot be read (a flash read error, a mode that shuts
// soundtapd out) may still hold the owner's outputs: switching one on again must not
// replace it with that one alone.
func TestUnreadableFileIsNotOverwritten(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 file")
	}

	path := filepath.Join(t.TempDir(), "outputs.json")
	saved := []byte(`{"devices":[{"id":"airplay-001122334455","kind":"airplay","name":"Study",` +
		`"addr":"192.168.1.21:5000","on":true,"percent":35}]}`)

	err := os.WriteFile(path, saved, 0o000)
	if err != nil {
		t.Fatal(err)
	}

	hub, _ := newHub(t, path)

	err = hub.SetMember(kitchen, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())

	err = os.Chmod(path, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if data, _ := os.ReadFile(path); !bytes.Equal(data, saved) {
		t.Fatalf("unreadable outputs file overwritten with %s", data)
	}
}

const (
	btSpeaker = "bluetooth-aabbccddee01"
	btPhones  = "bluetooth-aabbccddee02"
)

// btSearch has a Bluetooth search find a speaker and headphones, and waits for it.
func btSearch(t *testing.T, hub *Hub, env *world) {
	t.Helper()

	env.mu.Lock()
	env.btFound = []btout.Found{
		{Addr: "AA:BB:CC:DD:EE:01", Name: "Kitchen\x07 speaker"},
		{Addr: "AA:BB:CC:DD:EE:02", Name: ""},
	}
	env.mu.Unlock()

	err := hub.FindBluetooth()
	if err != nil {
		t.Fatal(err)
	}

	eventually(t, func() bool { return hub.Has(btSpeaker) })
}

// btOn switches the found Bluetooth speaker on and waits until it is paired.
func btOn(t *testing.T, hub *Hub) {
	t.Helper()

	err := hub.SetMember(btSpeaker, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()

		dev := hub.devices[btSpeaker]

		return !dev.unpaired && !dev.dialing
	})
}

// A Bluetooth search lists what it found for as long as BlueZ remembers it; switching one
// on keeps it, pairs it and plays, and the kept addresses go to bt.sh.
func TestBluetoothFoundKeptAndPlayed(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")
	hub, env := newHub(t, path)
	btSearch(t, hub, env)

	row := rowOf(t, hub, btSpeaker)
	if row.Kind != multiroom.KindBluetooth || row.Name != "Kitchen speaker" || !row.Connected || row.Member {
		t.Fatalf("found row %+v", row)
	}

	if name := rowOf(t, hub, btPhones).Name; name != "AA:BB:CC:DD:EE:02" {
		t.Errorf("a device without a name is listed as %q", name)
	}

	btOn(t, hub)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	session := env.session(t, 0)

	eventually(t, func() bool { return rowOf(t, hub, btSpeaker).State == StatePlaying })

	env.mu.Lock()
	pairs, dials, kept := env.btPairs, env.btDials, env.btKept
	env.mu.Unlock()

	want := []string{"AA:BB:CC:DD:EE:01"}
	if !slices.Equal(pairs, want) || !slices.Equal(dials, want) || !slices.Equal(kept, want) {
		t.Errorf("paired %q, dialled %q, kept %q", pairs, dials, kept)
	}

	if hub.devices[btSpeaker].resampler != nil {
		t.Error("a Bluetooth session got the AirPlay resampler")
	}

	if session.lastVolume() != defaultPercent {
		t.Errorf("volume %d", session.lastVolume())
	}

	if !hub.IsBluetooth("aa:bb:cc:dd:ee:01") || hub.IsBluetooth("AA:BB:CC:DD:EE:02") {
		t.Error("IsBluetooth does not tell a kept output from a found one")
	}

	// What was found and not kept goes when BlueZ forgets it; the kept one stays, and is
	// there after a restart.
	env.advance(btFoundFor)
	hub.keep(t.Context())

	if hub.Has(btPhones) || !hub.Has(btSpeaker) {
		t.Fatalf("rows after the search expired %+v", hub.Rows())
	}

	again, _ := newHub(t, path)
	if row := rowOf(t, again, btSpeaker); !row.Member || !row.Connected || row.Kind != multiroom.KindBluetooth {
		t.Errorf("row after a restart %+v", row)
	}
}

// One radio, one stream: a second Bluetooth output cannot be switched on beside the first.
func TestOneBluetoothAtATime(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)

	err := hub.SetMember(btSpeaker, true)
	if err != nil {
		t.Fatal(err)
	}

	err = hub.SetMember(btPhones, true)
	if !errors.Is(err, ErrOneBluetooth) {
		t.Fatalf("a second Bluetooth output: %v", err)
	}

	// Switching the first off frees the radio for the other.
	err = hub.SetMember(btSpeaker, false)
	if err != nil {
		t.Fatal(err)
	}

	err = hub.SetMember(btPhones, true)
	if err != nil {
		t.Errorf("after the first went off: %v", err)
	}
}

// A found device that may not be switched on is not kept: it stays a found row, and leaves
// the list with the search. Kept, a Bluetooth device would stay unpaired after BlueZ forgot
// it, and say "Not responding" whenever it is switched on.
func TestRefusedOutputIsNotKept(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)
	btOn(t, hub)

	err := hub.SetMember(btPhones, true)
	if !errors.Is(err, ErrOneBluetooth) {
		t.Fatalf("a second Bluetooth output: %v", err)
	}

	plain := map[string]string{"et": "0"}
	env.instances = []mdns.Instance{instance("0000000000ff", "Hall", "192.168.1.41:7000", plain)}

	for i := range MaxOn - 1 {
		room := fmt.Sprintf("00000000000%d", i+1)
		env.instances = append(env.instances, instance(room, "Room "+room, "192.168.1.40:7000", plain))
	}

	hub.scan(t.Context())

	for i := range MaxOn - 1 {
		err = hub.SetMember(fmt.Sprintf("airplay-00000000000%d", i+1), true)
		if err != nil {
			t.Fatal(err)
		}
	}

	err = hub.SetMember("airplay-0000000000ff", true)
	if !errors.Is(err, ErrFull) {
		t.Fatalf("a fifth output: %v", err)
	}

	if kept := hub.Devices(); slices.ContainsFunc(kept, func(d Device) bool {
		return d.ID == btPhones || d.ID == "airplay-0000000000ff"
	}) {
		t.Errorf("a refused output was kept: %+v", kept)
	}

	env.advance(btFoundFor)
	hub.keep(t.Context())

	if hub.Has(btPhones) {
		t.Errorf("the refused Bluetooth device is still listed after BlueZ forgot it: %+v", rowOf(t, hub, btPhones))
	}
}

// While a phone plays to this speaker over Bluetooth, the Bluetooth output rests and its row
// says why; it plays again when the phone is done.
func TestBluetoothRestsWhileAPhonePlays(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)
	btOn(t, hub)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	first := env.session(t, 0)

	eventually(t, func() bool { return rowOf(t, hub, btSpeaker).State == StatePlaying })

	changes := env.changes.Load()

	env.phone.Store(true)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	if row := rowOf(t, hub, btSpeaker); row.State != StatePhone || !row.Member {
		t.Fatalf("with a phone playing: %+v", row)
	}
	// Nothing plays along meanwhile: the phone's sound is not delayed for an output that rests,
	// and soundtapd hears so.
	if hub.Active() || env.changes.Load() != changes+1 {
		t.Fatalf("while the only output rests for a phone: active %v, %d changes", hub.Active(),
			env.changes.Load()-changes)
	}

	eventually(t, first.closed.Load)

	env.phone.Store(false)
	hub.keep(t.Context())

	if !hub.Active() || env.changes.Load() != changes+2 {
		t.Fatalf("after the phone: active %v, %d changes", hub.Active(), env.changes.Load()-changes)
	}

	hub.TapMix(block(1))
	hub.keep(t.Context())
	env.session(t, 1)

	eventually(t, func() bool { return rowOf(t, hub, btSpeaker).State == StatePlaying })
}

// A Bluetooth device that will not pair switches off as refused; one that does not answer
// is called again, after a longer pause than a network device.
func TestBluetoothDialFailures(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)
	btOn(t, hub)

	env.failDials(btout.ErrGone)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	eventually(t, func() bool { return rowOf(t, hub, btSpeaker).State == StateUnreachable })

	hub.mu.Lock()
	wait := hub.devices[btSpeaker].retry.Sub(env.clock())
	hub.mu.Unlock()

	if wait != busyRetryAfter {
		t.Errorf("called again after %v", wait)
	}
	// No mDNS search for it: that cannot find a Bluetooth device.
	hub.mu.Lock()
	hub.lease = time.Time{}
	due := hub.scanDue(env.clock().Add(2*scanEvery), true)
	hub.scanning = false
	hub.mu.Unlock()

	if due {
		t.Error("an unreachable Bluetooth output starts an mDNS search")
	}

	env.failDials(btout.ErrRefused)
	env.advance(busyRetryAfter)
	hub.TapMix(block(1))
	hub.keep(t.Context())

	eventually(t, func() bool { return rowOf(t, hub, btSpeaker).State == StateRefused })

	if rowOf(t, hub, btSpeaker).Member {
		t.Error("a refusing device stayed on")
	}
}

// Forgetting a Bluetooth output needs no wait for it to go: it stops, leaves the list and
// the file, and is unpaired.
func TestForgetBluetoothUnpairs(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)

	// One only found is not paired: it leaves the list, and nothing is unpaired.
	err := hub.Forget(btPhones)
	if err != nil || hub.Has(btPhones) {
		t.Fatalf("forgetting a found device: %v", err)
	}

	btOn(t, hub)
	env.advance(btFoundFor)
	hub.keep(t.Context())

	err = hub.Forget(btSpeaker)
	if err != nil {
		t.Fatal(err)
	}

	if hub.Has(btSpeaker) || len(hub.BluetoothAddrs()) != 0 {
		t.Errorf("still kept: %+v", hub.Rows())
	}

	eventually(t, func() bool {
		env.mu.Lock()
		defer env.mu.Unlock()

		return slices.Equal(env.btForgot, []string{"AA:BB:CC:DD:EE:01"})
	})

	hub.keep(t.Context())

	env.mu.Lock()
	kept := env.btKept
	env.mu.Unlock()

	if len(kept) != 0 {
		t.Errorf("bt.sh still told %q", kept)
	}
}

// A found device is paired as soon as it is switched on, with nothing playing: BlueZ forgets
// it 30 s after the search. One that will not pair switches off as refused; one that does
// not answer is paired again later, and nothing is dialled before it is paired.
func TestBluetoothPairsAtOnce(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)

	env.mu.Lock()
	env.pairErr = btout.ErrGone
	env.mu.Unlock()

	err := hub.SetMember(btSpeaker, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	eventually(t, func() bool { return rowOf(t, hub, btSpeaker).State == StateUnreachable })

	hub.TapMix(block(1))
	hub.keep(t.Context())

	env.mu.Lock()
	pairs, dials := len(env.btPairs), len(env.btDials)
	env.pairErr = btout.ErrRefused
	env.mu.Unlock()

	if pairs != 1 || dials != 0 {
		t.Fatalf("paired %d times, dialled %d times before the retry", pairs, dials)
	}

	env.advance(busyRetryAfter)
	hub.keep(t.Context())
	eventually(t, func() bool { return rowOf(t, hub, btSpeaker).State == StateRefused })

	if rowOf(t, hub, btSpeaker).Member {
		t.Error("a device refusing to pair stayed on")
	}
}

// A found device switched on while a phone plays to the speaker is paired at once too, and
// rests once paired: BlueZ forgets it 30 s after the search, and the phone may play for hours.
func TestBluetoothPairsWhileAPhonePlays(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)
	env.phone.Store(true)

	err := hub.SetMember(btSpeaker, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	eventually(t, func() bool {
		env.mu.Lock()
		defer env.mu.Unlock()

		return len(env.btPairs) == 1
	})
	eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()

		return !hub.devices[btSpeaker].dialing
	})

	hub.TapMix(block(1))
	hub.keep(t.Context())

	env.mu.Lock()
	dials := len(env.btDials)
	env.mu.Unlock()

	if row := rowOf(t, hub, btSpeaker); row.State != StatePhone || dials != 0 {
		t.Fatalf("paired while a phone plays: %+v, dialled %d times", row, dials)
	}
}

// A kept device that did not pair, here one that had left pairing mode, is paired as soon as
// a new search finds it, while BlueZ knows it: not at the end of a pause that grew while it
// did not answer, by when BlueZ has forgotten it again. So is one kept from before a
// restart, which a search lists only when it is not paired, with nothing playing.
func TestBluetoothSearchPairsAKeptDevice(t *testing.T) {
	t.Parallel()

	pairs := func(env *world) int {
		env.mu.Lock()
		defer env.mu.Unlock()

		return len(env.btPairs)
	}
	// search is btSearch for a hub that keeps the device already: it waits for the end.
	search := func(hub *Hub, env *world) {
		btSearch(t, hub, env)
		eventually(t, func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()

			return !hub.btScanning
		})
	}

	hub, env := newHub(t, "")
	btSearch(t, hub, env)

	env.mu.Lock()
	env.pairErr = btout.ErrGone
	env.mu.Unlock()

	err := hub.SetMember(btSpeaker, true)
	if err != nil {
		t.Fatal(err)
	}

	for try := 1; try <= 2; try++ {
		hub.keep(t.Context())
		eventually(t, func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()

			return pairs(env) == try && !hub.devices[btSpeaker].dialing
		})
		env.advance(busyRetryAfter)
	}

	env.mu.Lock()
	env.pairErr = nil
	env.mu.Unlock()

	search(hub, env)
	hub.keep(t.Context())
	eventually(t, func() bool { return pairs(env) == 3 })

	path := filepath.Join(t.TempDir(), "outputs.json")

	err = Write(path, []Device{{ID: btSpeaker, Kind: multiroom.KindBluetooth, Name: "Kitchen", On: true}})
	if err != nil {
		t.Fatal(err)
	}

	again, env := newHub(t, path)
	search(again, env)
	again.keep(t.Context())
	eventually(t, func() bool { return pairs(env) == 1 })
}

// A Bluetooth session is paired: a search that listed the device while its dial paired it
// must not leave it marked unpaired, or it would play on while a phone plays.
func TestSessionMeansPaired(t *testing.T) {
	t.Parallel()

	dev := &device{Device: Device{ID: btSpeaker, Kind: multiroom.KindBluetooth}, unpaired: true}
	dev.start(nil)

	if dev.unpaired {
		t.Fatal("a device with a Bluetooth session is still marked unpaired")
	}
}

// A device forgotten while it pairs is unpaired again when the pairing ends: else it would
// be left paired and trusted, and taken for a phone.
func TestForgetWhilePairing(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)

	gate := make(chan struct{})

	env.mu.Lock()
	env.pairGate = gate
	env.mu.Unlock()

	err := hub.SetMember(btSpeaker, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	eventually(t, func() bool {
		env.mu.Lock()
		defer env.mu.Unlock()

		return len(env.btPairs) == 1
	})

	err = hub.Forget(btSpeaker)
	if err != nil {
		t.Fatal(err)
	}

	close(gate)
	eventually(t, func() bool {
		env.mu.Lock()
		defer env.mu.Unlock()

		return len(env.btForgot) == 2
	})
}

// A device switched off while it pairs stays paired, and its row says nothing of it.
func TestSwitchOffWhilePairing(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	btSearch(t, hub, env)

	gate := make(chan struct{})

	env.mu.Lock()
	env.pairGate = gate
	env.mu.Unlock()

	err := hub.SetMember(btSpeaker, true)
	if err != nil {
		t.Fatal(err)
	}

	hub.keep(t.Context())
	eventually(t, func() bool {
		env.mu.Lock()
		defer env.mu.Unlock()

		return len(env.btPairs) == 1
	})

	err = hub.SetMember(btSpeaker, false)
	if err != nil {
		t.Fatal(err)
	}

	close(gate)
	eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()

		return !hub.devices[btSpeaker].dialing
	})

	hub.mu.Lock()
	dev := hub.devices[btSpeaker]
	unpaired, state := dev.unpaired, dev.state
	hub.mu.Unlock()

	if unpaired || state != "" {
		t.Errorf("unpaired %v, state %q after the pairing of a row switched off", unpaired, state)
	}
}

// A speaker without Bluetooth to send with has no such outputs: no search, and a file from
// one that had brings none in.
func TestNoBluetooth(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")

	err := Write(path, []Device{{ID: btSpeaker, Kind: multiroom.KindBluetooth, Name: "Kitchen", On: true, Percent: 30}})
	if err != nil {
		t.Fatal(err)
	}

	hub := New(Deps{
		Path: path, SoundDelay: func() time.Duration { return time.Second }, Hold: func() bool { return false },
		OffAtStart: false, Changed: nil, Scan: nil, Ours: nil, Dial: nil, DialCast: nil,
		DialBluetooth: nil, PairBluetooth: nil, ScanBluetooth: nil, ForgetBluetooth: nil,
		PhonePlays: nil, KeptBluetooth: nil, Now: nil, Log: slog.New(slog.DiscardHandler),
	})

	if !errors.Is(hub.FindBluetooth(), ErrNoBluetooth) {
		t.Error("a search ran without Bluetooth")
	}

	if hub.Has(btSpeaker) {
		t.Error("a Bluetooth output was read in without Bluetooth")
	}
}

func TestBluetoothIDs(t *testing.T) {
	t.Parallel()

	if kindOf(btSpeaker) != multiroom.KindBluetooth || btAddr(btSpeaker) != "AA:BB:CC:DD:EE:01" {
		t.Errorf("kind %s, address %s", kindOf(btSpeaker), btAddr(btSpeaker))
	}

	for _, id := range []string{"bluetooth-aabbccddee0", "bluetooth-AABBCCDDEE01", "bluetooth-aabbccddee0g"} {
		if idRE.MatchString(id) {
			t.Errorf("%s taken for an id", id)
		}
	}
}

// A speaker found before discovery knew it, or kept by an older version that listed SoundTap
// speakers, leaves the list and the file once it is known as one, and plays no longer.
func TestSpeakerLeavesTheList(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")
	hub, env := newHub(t, path)
	session := playing(t, hub, env, 0)

	env.learn("AABBCCDDEEFF")
	hub.keep(t.Context())

	if hub.Active() {
		t.Fatal("the speaker still plays as an output")
	}

	eventually(t, session.closed.Load)

	listed := slices.ContainsFunc(hub.Rows(), func(row multiroom.Client) bool { return row.ID == kitchen })
	if listed || hub.Has(kitchen) {
		t.Fatal("a speaker discovery knows is still an output")
	}

	hub.keep(t.Context())

	again, _ := newHub(t, path)
	if len(again.Devices()) != 0 {
		t.Fatalf("the file still keeps %+v", again.Devices())
	}
}

// An output kept on is not played on once discovery knows it as a speaker, by its id too:
// the list need not be open for it to go.
func TestKeptSpeakerIsNotPlayedOn(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")

	err := Write(path, []Device{{
		ID: kitchen, Kind: multiroom.KindAirPlay, Name: "Kitchen",
		Addr: netip.MustParseAddrPort("192.168.1.20:7000"), On: true, Percent: defaultPercent,
	}})
	if err != nil {
		t.Fatal(err)
	}

	hub, env := newHub(t, path)
	env.learn("AABBCCDDEEFF")

	hub.TapMix(block(1))
	hub.keep(t.Context())
	hub.keep(t.Context())

	env.mu.Lock()
	dialled := len(env.sessions)
	env.mu.Unlock()

	if len(hub.Devices()) != 0 || dialled != 0 {
		t.Fatalf("kept %+v, dialled %d", hub.Devices(), dialled)
	}
}

// A kept output's address is only where it was last seen: a speaker that takes it after a
// new lease leaves the output kept, but the sound no longer goes there. Its row says
// unreachable, and the search that starts for it finds where it went.
func TestKeptOutputSurvivesASpeakerAtItsAddress(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")
	session := playing(t, hub, env, 0)

	env.learn("192.168.1.20")
	hub.keep(t.Context())

	if !hub.Has(kitchen) {
		t.Fatalf("an output was forgotten for its address alone: %+v", hub.Devices())
	}

	eventually(t, session.closed.Load)

	if row := rowOf(t, hub, kitchen); !row.Member || row.State != StateUnreachable {
		t.Fatalf("still played on at a speaker's address: row %+v", row)
	}

	env.mu.Lock()
	env.instances = []mdns.Instance{
		instance("AABBCCDDEEFF", "Kitchen", "192.168.1.66:7000", map[string]string{"et": "0,4"}),
	}
	env.mu.Unlock()

	hub.scan(t.Context())

	if row := rowOf(t, hub, kitchen); row.Member || row.State != StateMoved {
		t.Fatalf("found at its new address: row %+v", row)
	}
}

// An output kept on whose address a speaker took while the sound rested, as after a
// router's restart that handed the addresses out anew, is not called there: the speaker
// would play the mix through its own AirPlay receiver.
func TestKeptOutputIsNotCalledAtASpeakersAddress(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "outputs.json")

	err := Write(path, []Device{{
		ID: kitchen, Kind: multiroom.KindAirPlay, Name: "Kitchen",
		Addr: netip.MustParseAddrPort("192.168.1.20:7000"), On: true, Percent: defaultPercent,
	}})
	if err != nil {
		t.Fatal(err)
	}

	hub, env := newHub(t, path)
	env.learn("192.168.1.20")

	hub.TapMix(block(1))
	hub.keep(t.Context())
	eventually(t, func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()

		return !hub.devices[kitchen].dialing
	})
	hub.keep(t.Context())

	env.mu.Lock()
	dialled := len(env.sessions)
	env.mu.Unlock()

	if row := rowOf(t, hub, kitchen); dialled != 0 || !row.Member || row.State != StateUnreachable {
		t.Fatalf("dialled %d, row %+v", dialled, row)
	}
}

// A kept output that announces itself as a SoundTap speaker at its own address is
// forgotten, though discovery does not know it (yet); at another address it is anybody's
// announcement and the kept output stays.
func TestKeptAnnouncedSpeakerIsForgotten(t *testing.T) {
	t.Parallel()

	hub, env := newHub(t, "")

	for _, output := range []string{kitchen, study} {
		err := hub.SetMember(output, true)
		if err != nil {
			t.Fatal(err)
		}
	}

	marked := map[string]string{"et": "0,1", "am": soundTapModel}

	env.mu.Lock()
	env.instances = []mdns.Instance{
		instance("AABBCCDDEEFF", "Kitchen", "192.168.1.20:7000", marked),
		instance("001122334455", "Study", "192.168.1.66:5000", marked),
	}
	env.mu.Unlock()

	hub.scan(t.Context())

	if hub.Has(kitchen) || !hub.Has(study) {
		t.Fatalf("kept %+v", hub.Devices())
	}
}
