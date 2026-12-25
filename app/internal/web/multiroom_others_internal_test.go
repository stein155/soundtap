// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/snapcast"
)

// Another Snapcast device that is gone can be forgotten; one still connected, this speaker's
// own client and an unknown id are refused, and none of those reach snapserver.
func TestForgetMultiroomClient(t *testing.T) {
	t.Parallel()

	fake := &fakeMultiroom{statuses: []snapcast.Status{multiroomStatus()}}
	handler := multiroomHandler(fake)

	for _, test := range []struct {
		id   string
		want int
	}{
		{"offline", http.StatusNoContent},
		{"peer", http.StatusConflict},
		{"local", http.StatusConflict},
		{"nobody", http.StatusNotFound},
		{"bad%20id", http.StatusBadRequest},
	} {
		rec := multiroomRequest(t, handler, http.MethodDelete, "/api/multiroom/clients/"+test.id, "")
		if rec.Code != test.want {
			t.Errorf("DELETE %s = %d %s, want %d", test.id, rec.Code, rec.Body, test.want)
		}
	}

	if !slices.Equal(fake.deleted, []string{"offline"}) {
		t.Fatalf("deleted %v, want only the offline device", fake.deleted)
	}
}

// snapcastMDNS is the mDNS responder, recording whether _snapcast._tcp is announced.
type snapcastMDNS struct {
	fakeMDNS

	mu  sync.Mutex
	set []bool
}

func (m *snapcastMDNS) SetSnapcast(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.set = append(m.set, on)
}

// The speaker is findable for other Snapcast devices while it leads a group, and stops being
// findable when the group is gone.
func TestLeaderAnnouncesSnapcastWhileItLeads(t *testing.T) {
	t.Parallel()

	leading := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{
		{ID: "local", Connected: true}, {ID: "soundtap-keuken", Connected: true},
	}}}}
	alone := snapcast.Status{Groups: []snapcast.Group{{ID: "g", Clients: []snapcast.ClientInfo{
		{ID: "local", Connected: true},
	}}}}
	fake := &fakeMultiroom{statuses: []snapcast.Status{leading, alone}}
	mdns := &snapcastMDNS{}
	srv := testServer()
	srv.log = slog.New(slog.DiscardHandler)
	srv.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = fake, "local" })
	srv.AttachForTest(func(h *Attached) { h.Audio.MultiroomActive = func(bool) {} })
	srv.SetMDNS(mdns)

	multiroom.SyncListeners(context.Background(), srv.groupEnv())
	multiroom.SyncListeners(context.Background(), srv.groupEnv())

	if !slices.Equal(mdns.set, []bool{true, false}) {
		t.Fatalf("SetSnapcast %v, want on while leading, then off", mdns.set)
	}
}

// watchingMultiroom is a snapserver that reports one connect as soon as it is watched.
type watchingMultiroom struct{ *fakeMultiroom }

func (watchingMultiroom) Watch(_ context.Context, onJoin func()) { onJoin() }

// A device that connects is muted on snapserver's notice, before any watch tick; the real
// client offers the watch this needs.
func TestWatchNewcomersMutesOnConnect(t *testing.T) {
	t.Parallel()

	var _ interface {
		Watch(ctx context.Context, onJoin func())
	} = snapcast.New()

	phone := snapcast.ClientInfo{ID: "4f2c9a1e-phone", Connected: true}
	phone.Config.Volume.Percent = 100
	fake := &fakeMultiroom{statuses: []snapcast.Status{{Groups: []snapcast.Group{
		{ID: "g", Clients: []snapcast.ClientInfo{{ID: "local", Connected: true}}},
		{ID: "g-phone", Clients: []snapcast.ClientInfo{phone}},
	}}}}
	srv := testServer()
	srv.log = slog.New(slog.DiscardHandler)
	srv.ReconfigureForTest(func(o *Options) {
		o.Multiroom.Backend, o.Multiroom.LocalID = watchingMultiroom{fake}, "local"
	})

	srv.WatchNewcomers(t.Context())

	if fake.volumeID != "4f2c9a1e-phone" || !fake.volume.Muted {
		t.Fatalf("set %q to %+v, want the phone muted", fake.volumeID, fake.volume)
	}
}
