// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/web"
)

const playsJazz = `play {"name":"Jazz","stationId":"s24896"}`

// listening is a server that plays a station, and the speakers with these ids that listen
// to it.
func listening(t *testing.T, ids ...string) (*web.Server, []*peerRoom) {
	t.Helper()

	srv, spk := homeServer(t)

	err := spk.Select(t.Context(), "TUNEIN", "stationurl", speaker.StationLocation("s24896"), "Jazz", "", "")
	if err != nil {
		t.Fatal(err)
	}

	rooms := make([]*peerRoom, 0, len(ids))
	for _, id := range ids {
		rooms = append(rooms, room(t, srv, id, "MULTIROOM", "192.168.1.42"))
	}

	return srv, rooms
}

// eventually waits until ok.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()

	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

// starting starts a scene and returns where the status of the answer comes.
func starting(t *testing.T, handler http.Handler, sceneID string) <-chan int {
	t.Helper()

	answered := make(chan int, 1)

	go func() { answered <- do(t, handler, "POST", "/api/scenes/"+sceneID+"/start", "").Code }()

	return answered
}

// The first that was let go cannot play the station: the next one does, and brings the rest in.
func TestTheNextListenerPlaysOnWhenTheFirstCannot(t *testing.T) {
	t.Parallel()

	srv, rooms := listening(t, "ATTIC", "BATH", "CELLAR")
	attic, bath, cellar := rooms[0], rooms[1], rooms[2]
	attic.refuse["/api/play"], bath.refuse["/api/play"] = 1, 1
	handler := srv.Handler()

	started(t, handler, made(t, handler, sceneOn("Radio", selfID)))

	if !attic.was(playsJazz) || !bath.was(playsJazz) || !cellar.was(playsJazz) {
		t.Fatalf("asked %q, %q and %q", attic.asked, bath.asked, cellar.asked)
	}

	if !cellar.was(`multiroom/invite {"ip":"`+attic.host) || !cellar.was(`multiroom/invite {"ip":"`+bath.host) {
		t.Errorf("the cellar was asked %q", cellar.asked)
	}
}

// One that does not come back into the group holds up nobody.
func TestAListenerThatDoesNotJoinHoldsUpNobody(t *testing.T) {
	t.Parallel()

	srv, rooms := listening(t, "ATTIC", "BATH", "CELLAR")
	attic, bath, cellar := rooms[0], rooms[1], rooms[2]
	attic.refusing(bath.host)

	handler := srv.Handler()
	answered := starting(t, handler, made(t, handler, sceneOn("Radio", selfID)))

	eventually(t, "the cellar plays on", func() bool {
		return attic.was(`multiroom/invite {"ip":"`+cellar.host) && cellar.was(`volume {"volume":33}`)
	})

	if bath.was(`volume {"volume":33}`) {
		t.Error("the bathroom joined, so this shows nothing")
	}

	attic.refusing("")

	if code := <-answered; code != http.StatusOK || !bath.was(`volume {"volume":33}`) {
		t.Errorf("%d, and the bathroom was asked %q", code, bath.asked)
	}
}

// A speaker that does not leave its group is asked once more.
func TestAListenerIsAskedTwiceToLeave(t *testing.T) {
	t.Parallel()

	srv, rooms := listening(t, "ATTIC")
	attic := rooms[0]
	attic.refuse["/api/multiroom/follow"] = 1
	handler := srv.Handler()

	started(t, handler, made(t, handler, sceneOn("Radio", selfID)))

	leaves := `multiroom/follow {"host":""}`
	if want := []string{leaves, leaves, playsJazz, `volume {"volume":33}`}; !slices.Equal(attic.asked, want) {
		t.Fatalf("the attic was asked %q, want %q", attic.asked, want)
	}
}

// A second scene leaves the speakers the first let go alone while they start again.
func TestASecondSceneLetsListenersPlayOn(t *testing.T) {
	t.Parallel()

	srv, rooms := listening(t, "ATTIC", "BATH")
	attic, bath := rooms[0], rooms[1]
	attic.held = "/api/play"
	handler := srv.Handler()
	first, second := made(t, handler, sceneOn("Radio", selfID)), made(t, handler, sceneOn("Party", selfID))

	answered := starting(t, handler, first)

	eventually(t, "the attic starts the station", func() bool { return attic.was(playsJazz) })

	if got := started(t, handler, second); !slices.Equal(got, []string{selfID + " playing"}) {
		t.Fatalf("got %v", got)
	}

	if code := <-answered; code != http.StatusConflict {
		t.Errorf("the first scene answered %d", code)
	}

	close(attic.release)
	eventually(t, "the bathroom plays on", func() bool { return bath.was(`volume {"volume":33}`) })

	attic.mu.Lock()
	defer attic.mu.Unlock()

	want := []string{
		`multiroom/follow {"host":""}`, playsJazz, `volume {"volume":33}`,
		`multiroom/invite {"ip":"` + bath.host + `"}`,
	}

	slices.Sort(want)

	if got := slices.Sorted(slices.Values(attic.asked)); !slices.Equal(got, want) {
		t.Errorf("the attic was asked %q, want %q", got, want)
	}
}

// A second scene that takes the speaker the others would join: they play on without it.
func TestASecondSceneTakesOneOfTheListeners(t *testing.T) {
	t.Parallel()

	srv, rooms := listening(t, "ATTIC", "BATH")
	attic, bath := rooms[0], rooms[1]
	attic.held = "/api/play"
	handler := srv.Handler()
	first := made(t, handler, sceneOn("Radio", selfID))
	second := made(t, handler, sceneOn("Party", selfID, "ATTIC"))

	answered := starting(t, handler, first)

	eventually(t, "the attic starts the station", func() bool { return attic.was(playsJazz) })

	if got := started(t, handler, second); !slices.Equal(got, []string{selfID + " playing", "ATTIC playing"}) {
		t.Fatalf("got %v", got)
	}

	if code := <-answered; code != http.StatusConflict {
		t.Errorf("the first scene answered %d", code)
	}

	if !bath.was(playsJazz) || !bath.was(`volume {"volume":33}`) {
		t.Errorf("the bathroom was asked %q", bath.asked)
	}

	if attic.was("invite") || !attic.was(`multiroom/follow {"host":"192.168.1.42"`) ||
		!attic.was(`volume {"volume":11}`) {
		t.Errorf("the attic was asked %q", attic.asked)
	}
}
