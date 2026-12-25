// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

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

	return info
}

// othersEnv is a leader's Env on fake, recording what the watch tick turned on.
func othersEnv(fake *othersFake, active, serve *[]bool, asked *[]string) Env {
	env := testEnv()
	env.Snapcast, env.LocalID = fake, "soundtap-local"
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
	fake := &othersFake{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g-local", Clients: []snapcast.ClientInfo{
			othersClient("soundtap-local", true, true), othersClient("soundtap-keuken", true, false),
		}},
		{ID: "g-phone", Clients: []snapcast.ClientInfo{phone}},
		{ID: "g-other", Clients: []snapcast.ClientInfo{othersClient("soundtap-tv", true, false)}},
	}}}

	var (
		active, serve []bool
		asked         []string
	)

	SyncListeners(context.Background(), othersEnv(fake, &active, &serve, &asked))

	if !slices.Equal(fake.muted, []string{"4f2c9a1e-phone"}) {
		t.Fatalf("muted %v, want only the phone", fake.muted)
	}

	if !slices.Equal(active, []bool{true}) || !slices.Equal(serve, []bool{true}) {
		t.Fatalf("active %v serve %v, want the group with its follower served", active, serve)
	}
	// A phone has no SoundTap API to ask for its chain, and plays on time by itself.
	if slices.Contains(asked, "192.0.2.30") || slices.Contains(fake.latency, "4f2c9a1e-phone") {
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

	var phone, speaker snapcast.ClientInfo

	phone.ID, phone.Host.Name, phone.Connected = "4f1c-uuid", "Pixel 8", true
	speaker.ID, speaker.Connected = "soundtap-keuken", true
	status := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{phone, speaker}}}}

	kinds := map[string]string{}
	for _, row := range Clients(status, "soundtap-zolder", nil, "", 0) {
		kinds[row.ID] = row.Kind
	}

	want := map[string]string{
		"soundtap-zolder": KindSoundTap, "soundtap-keuken": KindSoundTap, "4f1c-uuid": KindSnapcast,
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
