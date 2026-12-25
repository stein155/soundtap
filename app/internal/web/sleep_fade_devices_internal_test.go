// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/snapcast"
)

// devicesMultiroom is a snapserver with this speaker's client and a phone in its group; a
// volume set is what the next status reads.
type devicesMultiroom struct {
	mu     sync.Mutex
	status snapcast.Status
}

// newDevicesMultiroom has this speaker's own client at 100, a phone at phone and a TV muted
// at 50.
func newDevicesMultiroom(phone int) *devicesMultiroom {
	client := func(id string, percent int, muted bool) snapcast.ClientInfo {
		var c snapcast.ClientInfo

		c.ID, c.Connected, c.Host.IP = id, true, "10.0.0.9"
		c.Config.Volume = snapcast.Volume{Percent: percent, Muted: muted}

		return c
	}

	return &devicesMultiroom{status: snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{
		client(localClient, 100, false), client("phone", phone, false), client("tv", 50, true),
	}}}}}
}

// localClient is this speaker's own snapclient.
const localClient = "soundtap-local"

func (f *devicesMultiroom) GetStatus(context.Context) (snapcast.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	clients := append([]snapcast.ClientInfo(nil), f.status.Groups[0].Clients...)

	return snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: clients}}}, nil
}

func (f *devicesMultiroom) SetVolume(_ context.Context, id string, volume snapcast.Volume) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	for i := range f.status.Groups[0].Clients {
		if c := &f.status.Groups[0].Clients[i]; c.ID == id {
			c.Config.Volume = volume
		}
	}

	return nil
}

func (*devicesMultiroom) SetClients(context.Context, string, []string) error { return nil }
func (*devicesMultiroom) SetLatency(context.Context, string, int) error      { return nil }
func (*devicesMultiroom) DeleteClient(context.Context, string) error         { return nil }

func (f *devicesMultiroom) phone() snapcast.Volume { return f.client(1) }

// client is the volume of the client at i: 0 this speaker, 1 the phone, 2 the TV.
func (f *devicesMultiroom) client(i int) snapcast.Volume {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.status.Groups[0].Clients[i].Config.Volume
}

// fadeOutputs is one AirPlay output that is on.
type fadeOutputs struct {
	mu  sync.Mutex
	row multiroom.Client
}

func (f *fadeOutputs) Rows() []multiroom.Client {
	f.mu.Lock()
	defer f.mu.Unlock()

	return []multiroom.Client{f.row}
}

func (f *fadeOutputs) SetVolume(_ context.Context, _ string, percent int, muted bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.row.Percent, f.row.Muted = percent, muted

	return nil
}

func (f *fadeOutputs) Has(id string) bool         { return id == f.row.ID }
func (*fadeOutputs) Active() bool                 { return true }
func (*fadeOutputs) Find()                        {}
func (*fadeOutputs) FindBluetooth() error         { return nil }
func (*fadeOutputs) IsBluetooth(string) bool      { return false }
func (*fadeOutputs) SetMember(string, bool) error { return nil }
func (*fadeOutputs) SetDelay(string, int) error   { return nil }
func (*fadeOutputs) Forget(string) error          { return nil }
func (*fadeOutputs) Close() error                 { return nil }

func (f *fadeOutputs) level() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.row.Percent
}

// An AirPlay or Cast output and another Snapcast device play the mix at their own volume,
// which the leader's never reaches: the fade turns them down too, and gives them their levels
// back after standby, instead of cutting them off at full volume.
func TestSleepTimerFadesOutputsAndOtherDevices(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit = fadeUnit
	snap := newDevicesMultiroom(40)
	out := &fadeOutputs{row: multiroom.Client{
		ID: "airplay-kitchen", Kind: multiroom.KindAirPlay, Member: true, Connected: true, Percent: 60,
	}}
	srv.multiroom, srv.snapclientID = snap, localClient
	srv.SetOutputs(out)

	playStation(t, spk)
	setVolume(t, spk, 30)
	radioDo(t, srv.Handler(), http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "the phone and the output fading while playing", func() bool {
		return snap.phone().Percent < 40 && out.level() < 60 && !spk.IsStandby()
	})
	eventually(t, "standby", spk.IsStandby)
	eventually(t, "levels given back", func() bool { return snap.phone().Percent == 40 && out.level() == 60 })

	if snap.phone().Muted {
		t.Fatal("the phone was muted")
	}

	own, tv := snap.client(0), snap.client(2)
	if own.Percent != 100 || tv != (snapcast.Volume{Percent: 50, Muted: true}) {
		t.Fatalf("this speaker's own client %+v and the muted TV %+v were faded", own, tv)
	}
}

// An output switched off during the fade, or hung up on by its device, keeps the level it
// was last set to: that is the level it plays at when it is switched on again. The fade
// gives it back as it does one that stayed on, so it is not found nearly silent next time.
func TestSleepTimerGivesBackAnOutputSwitchedOffDuringTheFade(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit = fadeUnit
	out := &fadeOutputs{row: multiroom.Client{
		ID: "bluetooth-aabbccddee01", Kind: multiroom.KindBluetooth, Member: true, Connected: true, Percent: 60,
	}}
	srv.SetOutputs(out)

	playStation(t, spk)
	setVolume(t, spk, 30)
	radioDo(t, srv.Handler(), http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "the output fading", func() bool { return out.level() < 60 })

	out.mu.Lock()
	out.row.Member = false
	out.mu.Unlock()

	eventually(t, "standby", spk.IsStandby)
	eventually(t, "the output's level given back", func() bool { return out.level() == 60 })
}
