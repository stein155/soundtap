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

func newDevicesMultiroom(phone int) *devicesMultiroom {
	client := func(id string, percent int) snapcast.ClientInfo {
		var c snapcast.ClientInfo

		c.ID, c.Connected, c.Host.IP = id, true, "10.0.0.9"
		c.Config.Volume = snapcast.Volume{Percent: percent}

		return c
	}

	return &devicesMultiroom{status: snapcast.Status{Groups: []snapcast.Group{
		{ID: "g", Clients: []snapcast.ClientInfo{client("local", 100), client("phone", phone)}},
	}}}
}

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

func (f *devicesMultiroom) phone() snapcast.Volume {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.status.Groups[0].Clients[1].Config.Volume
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
	srv.multiroom, srv.snapclientID = snap, "local"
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
}
