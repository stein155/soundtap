// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/snapcast"
)

// othersFake is a leader's snapserver with a fixed status that records what was asked of it.
type othersFake struct {
	Backend

	mu        sync.Mutex
	status    snapcast.Status
	statusErr error
	muted     []string
	latency   []string
	deleted   []string
}

func (f *othersFake) GetStatus(context.Context) (snapcast.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.status, f.statusErr
}

func (f *othersFake) SetVolume(_ context.Context, id string, volume snapcast.Volume) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if volume.Muted {
		f.muted = append(f.muted, id)
	}

	return nil
}

func (f *othersFake) SetLatency(_ context.Context, id string, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.latency = append(f.latency, id)

	return nil
}

func (f *othersFake) DeleteClient(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.deleted = append(f.deleted, id)

	return nil
}

// othersClient is a snapcast client at the given volume.
func othersClient(id string, connected, muted bool) snapcast.ClientInfo {
	info := snapClient(id, connected)
	info.Config.Volume = snapcast.Volume{Percent: 50, Muted: muted}
	info.Host.IP = "addr-" + id

	return info
}

// othersEnv is a leader's Env on fake, recording what the watch tick turned on.
func othersEnv(fake *othersFake, active, serve *[]bool, asked *[]string) Env {
	env := testEnv()
	env.Snapcast, env.LocalID = fake, "soundtap-local"
	// Discovery sees every speaker of these tests at the address it connects from.
	env.DeviceIP = func(id string) string { return "addr-soundtap-" + id }
	env.Active = func(on bool) { *active = append(*active, on) }
	env.Serve = func(_ context.Context, on bool) { *serve = append(*serve, on) }
	env.Downstream = func(_ context.Context, ip string) (int, error) {
		*asked = append(*asked, ip)

		return 300, nil
	}

	return env
}

// A Snapcast app on a phone that found the leader lands in a group of its own, unmuted, and
// would hear the group at once. It is muted and kept out until somebody turns it on in the
// Group page; a SoundTap speaker in a group of its own is left alone.
func TestSyncListenersMutesAnOutsider(t *testing.T) {
	t.Parallel()

	phone := othersClient("4f2c9a1e-phone", true, false)
	phone.Host.IP = "192.0.2.30"
	// A LAN host that names itself like a speaker discovery knows elsewhere is no speaker.
	impostor := othersClient("soundtap-keuken2", true, false)
	impostor.Host.IP = "192.0.2.31"
	fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g-local", Clients: []snapcast.ClientInfo{
			othersClient("soundtap-local", true, true), othersClient("soundtap-keuken", true, false),
		}},
		{ID: "g-phone", Clients: []snapcast.ClientInfo{phone}},
		{ID: "g-impostor", Clients: []snapcast.ClientInfo{impostor}},
		{ID: "g-other", Clients: []snapcast.ClientInfo{othersClient("soundtap-tv", true, false)}},
	}}}

	var (
		active, serve []bool
		asked         []string
	)

	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	if !slices.Equal(fake.muted, []string{"4f2c9a1e-phone", "soundtap-keuken2"}) {
		t.Fatalf("muted %v, want the phone and the impostor", fake.muted)
	}

	if !slices.Equal(active, []bool{true}) || !slices.Equal(serve, []bool{true}) {
		t.Fatalf("active %v serve %v, want the group with its follower served", active, serve)
	}
	// A phone has no SoundTap API to ask for its chain, and plays on time by itself.
	if slices.Contains(asked, "192.0.2.30") || slices.Contains(fake.latency, "4f2c9a1e-phone") ||
		slices.Contains(asked, "192.0.2.31") {
		t.Fatalf("asked %v for a downstream, set latency on %v", asked, fake.latency)
	}
}

// A muted outsider is nobody listening: on a speaker with nobody else it keeps neither the tap
// nor the announcement on.
func TestAMutedOutsiderAloneIsNoListener(t *testing.T) {
	t.Parallel()

	fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g-local", Clients: []snapcast.ClientInfo{othersClient("soundtap-local", true, true)}},
		{ID: "g-pc", Clients: []snapcast.ClientInfo{othersClient("00:11:22:33:44:55", true, false)}},
	}}}

	var (
		active, serve []bool
		asked         []string
	)

	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	if !slices.Equal(active, []bool{false}) || !slices.Equal(serve, []bool{false}) {
		t.Fatalf("active %v serve %v, want neither", active, serve)
	}
}

// A device the owner added and then muted from its row is still in the group: muting it must
// not end the group, close the control port under the app, or withdraw the announcement.
func TestAMutedMemberStillListens(t *testing.T) {
	t.Parallel()

	fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g-local", Clients: []snapcast.ClientInfo{
			othersClient("soundtap-local", true, true), othersClient("phone-uuid", true, true),
		}},
	}}}

	var (
		active, serve []bool
		asked         []string
	)

	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	if !slices.Equal(active, []bool{true}) || !slices.Equal(serve, []bool{true}) {
		t.Fatalf("active %v serve %v, want the group to go on", active, serve)
	}
}

// A Snapcast device the owner added keeps the speaker findable and reachable after it stopped
// (Stop in the app, a TV switched off, a phone asleep), for as long as the list shows it: else
// the app could neither find the speaker nor show its play button, and the device could not
// come back without a second speaker grouped first. It no longer delays the speaker's sound.
// A speaker that followed and went does not keep it findable: it is invited back. Nor does
// a device added while this speaker led, once it follows another: it is found through that.
func TestAnAddedDeviceThatStoppedKeepsTheSpeakerFindable(t *testing.T) {
	t.Parallel()

	nowSec := time.Now().Unix()
	stopped := othersClient("phone-uuid", false, false)
	stopped.LastSeen.Sec = nowSec - int64((forgetAfter - time.Minute).Seconds())
	asleep := othersClient("tv-uuid", true, false)
	asleep.LastSeen.Sec = nowSec - int64((staleAfter + 20*time.Second).Seconds())
	gone := othersClient("old-phone", false, false)
	gone.LastSeen.Sec = nowSec - int64((forgetAfter + time.Minute).Seconds())
	follower := othersClient("soundtap-keuken", false, false)
	follower.LastSeen.Sec = nowSec - 60

	never := othersClient("never-seen", false, false)

	for _, row := range []struct {
		name     string
		member   snapcast.ClientInfo
		follows  bool
		findable bool
	}{
		{"stopped", stopped, false, true},
		{"asleep", asleep, false, true},
		{"gone for longer than the list shows it", gone, false, false},
		{"never seen", never, false, false},
		{"a speaker", follower, false, false},
		{"stopped while this speaker follows", stopped, true, false},
	} {
		fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
			{ID: "g-local", Clients: []snapcast.ClientInfo{othersClient("soundtap-local", true, true), row.member}},
		}}}

		var (
			active, serve []bool
			asked         []string
		)

		env := othersEnv(fake, &active, &serve, &asked)
		if row.follows {
			env.Path = filepath.Join(t.TempDir(), "follow")

			err := WriteFollow(env.Path, "192.168.1.20", "lead")
			if err != nil {
				t.Fatal(err)
			}
		}

		SyncListeners(context.Background(), env)

		if !slices.Equal(active, []bool{false}) || !slices.Equal(serve, []bool{row.findable}) {
			t.Errorf("%s: active %v serve %v, want no listener and findable %v", row.name, active, serve, row.findable)
		}
	}
}

// When snapserver does not answer nobody can listen: the announcement and the control port
// go rather than stay up for a server that is not there.
var errRefused = errors.New("connection refused")

func TestNoServerServesNothing(t *testing.T) {
	t.Parallel()

	fake := &othersFake{status: snapcast.Status{}, statusErr: errRefused}

	var (
		active, serve []bool
		asked         []string
	)

	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	if !slices.Equal(serve, []bool{false}) {
		t.Fatalf("serve %v, want off", serve)
	}
}

// A device that was turned on is in the leader's group, unmuted: it listens, it stays unmuted,
// and it keeps the speaker serving even with no other speaker in the group.
func TestAnAddedDeviceListens(t *testing.T) {
	t.Parallel()

	fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g-local", Clients: []snapcast.ClientInfo{
			othersClient("soundtap-local", true, true), othersClient("tv-uuid", true, false),
		}},
	}}}

	var (
		active, serve []bool
		asked         []string
	)

	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	if len(fake.muted) != 0 || !slices.Equal(active, []bool{true}) || !slices.Equal(serve, []bool{true}) {
		t.Fatalf("muted %v active %v serve %v", fake.muted, active, serve)
	}
}

// Forget drops a device that is gone; one that is connected, this speaker's own client and
// another SoundTap speaker (whose record keeps its membership over a standby) are refused.
func TestForget(t *testing.T) {
	t.Parallel()

	fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g-local", Clients: []snapcast.ClientInfo{
			othersClient("soundtap-local", true, true), othersClient("soundtap-keuken", false, false),
			othersClient("gone-phone", false, false), othersClient("here-phone", true, false),
		}},
	}}}
	env := testEnv()
	env.Snapcast, env.LocalID = fake, "soundtap-local"

	for name, want := range map[string]error{
		"gone-phone": nil, "here-phone": ErrClientConnected, "soundtap-local": ErrForgetSpeaker,
		"keuken": ErrForgetSpeaker, "nobody": ErrNoClient,
	} {
		err := Forget(context.Background(), env, name)
		if !errors.Is(err, want) && (want != nil || err != nil) {
			t.Errorf("Forget(%q) = %v, want %v", name, err, want)
		}
	}

	if !slices.Equal(fake.deleted, []string{"gone-phone"}) {
		t.Fatalf("deleted %v, want only the gone phone", fake.deleted)
	}
}

// Each row says what kind of device it is: a SoundTap speaker, or another Snapcast device
// that the Group page lists under other devices. This speaker's own row is a speaker even
// before snapserver has seen its client.
func TestClientsNameTheirKind(t *testing.T) {
	t.Parallel()

	var phone, speaker, impostor snapcast.ClientInfo

	phone.ID, phone.Host.Name, phone.Connected = "4f1c-uuid", "Pixel 8", true
	speaker.ID, speaker.Connected, speaker.Host.IP = "soundtap-keuken", true, "192.0.2.10"
	impostor.ID, impostor.Connected, impostor.Host.IP = "soundtap-woonkamer", true, "192.0.2.66"
	status := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{
		phone, speaker, impostor,
	}}}}
	speakers := func(id string) string {
		return map[string]string{"keuken": "192.0.2.10", "woonkamer": "192.0.2.11"}[id]
	}

	kinds := map[string]string{}
	for _, row := range Clients(status, "soundtap-zolder", nil, "", 0, speakers) {
		kinds[row.ID] = row.Kind
	}

	want := map[string]string{
		"soundtap-zolder": KindSoundTap, "soundtap-keuken": KindSoundTap, "4f1c-uuid": KindSnapcast,
		"soundtap-woonkamer": KindSnapcast,
	}
	if len(kinds) != len(want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}

	for id, kind := range want {
		if kinds[id] != kind {
			t.Errorf("%s is kind %q, want %q", id, kinds[id], kind)
		}
	}
}

// The moment snapserver reports a connect, a device nobody added is muted without waiting
// for the watch tick; one the owner added, and SoundTap speakers, keep their sound.
func TestMuteNewcomersMutesOnlyAnUnaddedDevice(t *testing.T) {
	t.Parallel()

	fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g-local", Clients: []snapcast.ClientInfo{
			othersClient("soundtap-local", true, true), othersClient("4f2c9a1e-added", true, false),
		}},
		{ID: "g-phone", Clients: []snapcast.ClientInfo{othersClient("b81d-phone", true, false)}},
		{ID: "g-other", Clients: []snapcast.ClientInfo{othersClient("soundtap-tv", true, false)}},
	}}}

	var (
		active, serve []bool
		asked         []string
	)

	env := othersEnv(fake, &active, &serve, &asked)
	MuteNewcomers(context.Background(), &env)

	if !slices.Equal(fake.muted, []string{"b81d-phone"}) {
		t.Fatalf("muted %v, want only the phone nobody added", fake.muted)
	}

	if len(active)+len(serve)+len(asked)+len(fake.latency) != 0 {
		t.Fatalf("a connect changed more than the mute: active %v serve %v asked %v latency %v",
			active, serve, asked, fake.latency)
	}
}

// snapserver keeps every client it ever saw, and any host on the network can connect to the
// stream port while this speaker leads, under any id. The watch tick forgets the clients
// outside the group that are gone: those the Group page no longer shows (offline longer than
// forgetAfter) at once, and every one of them when the list grows past strangerRoom, so a
// burst of made-up clients leaves no lasting trace. The group's own members stay, connected
// or not, with the membership a follower comes back to; so does a device that is there.
func TestSyncListenersForgetsGoneOutsiders(t *testing.T) {
	t.Parallel()

	nowSec := time.Now().Unix()
	seen := func(client snapcast.ClientInfo, ago time.Duration) snapcast.ClientInfo {
		client.LastSeen.Sec = nowSec - int64(ago/time.Second)

		return client
	}
	local := []snapcast.ClientInfo{
		othersClient("soundtap-local", true, true),
		seen(othersClient("soundtap-keuken", false, false), 3*time.Hour), // a member in standby
		seen(othersClient("old-phone", false, false), 3*time.Hour),       // an added device, away
	}
	groups := append(make([]snapcast.Group, 0, 44), []snapcast.Group{
		{ID: "g-local", Clients: local},
		{ID: "g-gone", Clients: []snapcast.ClientInfo{seen(othersClient("gone-phone", false, false), 2*time.Hour)}},
		{ID: "g-left", Clients: []snapcast.ClientInfo{seen(othersClient("left-phone", false, false), time.Minute)}},
		{ID: "g-here", Clients: []snapcast.ClientInfo{othersClient("here-phone", true, true)}},
	}...)

	var (
		active, serve []bool
		asked         []string
	)

	fake := &othersFake{status: snapcast.Status{Groups: groups}}
	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	if !slices.Equal(fake.deleted, []string{"gone-phone"}) {
		t.Fatalf("deleted %v, want only the phone gone for longer than the page shows it", fake.deleted)
	}

	// A burst: more made-up clients than a household has (strangerRoom), each gone a moment later.
	for i := range 40 {
		id := fmt.Sprintf("burst-%d", i)
		groups = append(groups, snapcast.Group{
			ID: "g-" + id, Clients: []snapcast.ClientInfo{seen(othersClient(id, false, false), time.Second)},
		})
	}

	fake = &othersFake{status: snapcast.Status{Groups: groups}}
	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	// 42 disconnected clients outside the group; one tick forgets forgetPerTick of them.
	if len(fake.deleted) != forgetPerTick || slices.Contains(fake.deleted, "here-phone") ||
		slices.Contains(fake.deleted, "soundtap-keuken") || slices.Contains(fake.deleted, "old-phone") ||
		!slices.Contains(fake.deleted, "left-phone") {
		t.Fatalf("deleted %d: %v, want a tick's worth of the disconnected clients outside the group",
			len(fake.deleted), fake.deleted)
	}
}

// Any host on the network can connect to the stream port with a name of its own choosing,
// up to the megabyte snapserver allows: control characters, a right-to-left override that
// turns the rest of the row around, or a page of text. The row shows it as an output's
// name is shown, printable and of a row's length.
func TestAnotherDevicesNameIsCleaned(t *testing.T) {
	t.Parallel()

	var named, unnamed, local snapcast.ClientInfo

	override := string(rune(0x202e)) // right-to-left override
	// An owner's name keeps what the name field lets in: an ideographic space and the
	// joiners that hold an emoji and Persian or Indic script together.
	ownerName := "\u5c45\u9593\u3000\U0001f468\u200d\U0001f469\u200d\U0001f467 \u0645\u06cc\u200c\u0631\u0648\u062f"

	named.ID, named.Connected = "4f1c-uuid", true
	named.Host.Name = "\x1b[2J" + override + "enohP" + strings.Repeat("x", 5000) + "\a"
	unnamed.ID, unnamed.Connected, unnamed.Host.Name = "pi-"+override+"keuken"+strings.Repeat("y", 200), true, "(none)"
	local.ID, local.Connected = "soundtap-zolder", true
	clients := []snapcast.ClientInfo{named, unnamed, local}
	status := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: clients}}}
	want := map[string]string{
		named.ID:   "[2JenohP" + strings.Repeat("x", 56),
		unnamed.ID: "pi-keuken" + strings.Repeat("y", 55),
		local.ID:   ownerName,
	}

	for _, row := range Clients(status, local.ID, nil, ownerName, 0, nil) {
		if row.Name != want[row.ID] {
			t.Errorf("row %.20q is named %.40q, want %.40q", row.ID, row.Name, want[row.ID])
		}
	}
}
