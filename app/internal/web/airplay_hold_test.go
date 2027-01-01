// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/web"
)

// airplayHoldRig is a server whose AirPlay stop hold is hold, with the sources its speaker
// passed through.
type airplayHoldRig struct {
	t       *testing.T
	srv     *web.Server
	spk     *speakerstate.Speaker
	handler http.Handler

	mu   sync.Mutex
	seen []string
}

func newAirPlayHoldRig(t *testing.T, hold time.Duration) *airplayHoldRig {
	t.Helper()

	srv, spk, _ := newServerSrv(t)
	srv.SetAirPlayStopHoldForTest(hold)

	rig := &airplayHoldRig{t: t, srv: srv, spk: spk, handler: srv.Handler()}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	ready := make(chan struct{})

	go func() {
		last, started := "", ready

		for {
			changed := spk.Changed()

			if now := spk.StatusSnapshot().Source; now != last {
				rig.mu.Lock()
				rig.seen = append(rig.seen, now)
				rig.mu.Unlock()

				last = now
			}

			if started != nil {
				close(started)
				started = nil
			}

			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
		}
	}()

	<-ready

	return rig
}

func (rig *airplayHoldRig) post(body string) {
	rig.t.Helper()

	if rec := doLoopbackCT(rig.t, rig.handler, "POST", "/api/source", "application/json", body); rec.Code != 200 {
		rig.t.Fatalf("POST source %s: %d (%s)", body, rec.Code, rec.Body)
	}
}

func (rig *airplayHoldRig) now() speaker.NowPlaying {
	var np speaker.NowPlaying
	decodeBody(rig.t, do(rig.t, rig.handler, "GET", "/api/now", ""), &np)

	return np
}

// sources is a copy of the sources the speaker passed through.
func (rig *airplayHoldRig) sources() []string {
	rig.mu.Lock()
	defer rig.mu.Unlock()

	return slices.Clone(rig.seen)
}

// stoodBy reports whether the speaker went to standby since it last played source.
func (rig *airplayHoldRig) stoodBy(source string) bool {
	rig.mu.Lock()
	defer rig.mu.Unlock()

	i := slices.Index(rig.seen, source)

	return i >= 0 && slices.Contains(rig.seen[i:], "STANDBY")
}

// A sender of video sound sets a stream up, tears it down and sets another up over the same
// connection, at the start and on a seek. The stop between them must not stand the speaker
// by: that stops shairport-sync and the sender reports the connection lost (Woonkamer,
// 2026-12-29). From standby and from another source that plays.
func TestAirPlayStopThenBeginKeepsSession(t *testing.T) {
	t.Parallel()

	for _, from := range []string{"", "BLUETOOTH"} {
		rig := newAirPlayHoldRig(t, 500*time.Millisecond)
		if from != "" {
			rig.post(`{"source":"` + from + `"}`)
		}

		rig.post(`{"source":"AIRPLAY"}`)
		rig.post(`{"source":"AIRPLAY","event":"stop"}`)
		rig.post(`{"source":"AIRPLAY"}`)
		// Past the hold: a release left armed would have run by now.
		time.Sleep(time.Second)
		// A seek later on does the same.
		rig.post(`{"source":"AIRPLAY","event":"stop"}`)
		rig.post(`{"source":"AIRPLAY"}`)
		time.Sleep(time.Second)

		if np := rig.now(); np.Source != "AIRPLAY" || rig.stoodBy("AIRPLAY") {
			t.Fatalf("from %q: source %q, passed through %v, want AIRPLAY throughout", from, np.Source, rig.sources())
		}
	}
}

// A sender that has gone sends nothing after its stop: the speaker stands by after the hold.
func TestAirPlayStopAloneReleases(t *testing.T) {
	t.Parallel()

	rig := newAirPlayHoldRig(t, 100*time.Millisecond)
	rig.post(`{"source":"AIRPLAY"}`)
	rig.post(`{"source":"AIRPLAY","event":"stop"}`)
	eventually(t, "AirPlay released after its stop", func() bool { return rig.now().Source == "STANDBY" })
}

// Another source that takes over inside the hold keeps the amp when the hold ends.
func TestAirPlayHoldLeavesNewSource(t *testing.T) {
	t.Parallel()

	rig := newAirPlayHoldRig(t, 500*time.Millisecond)
	rig.post(`{"source":"AIRPLAY"}`)
	rig.post(`{"source":"AIRPLAY","event":"stop"}`)

	if np := rig.now(); np.Source != "AIRPLAY" {
		t.Fatalf("inside the hold: source %q, want AIRPLAY", np.Source)
	}

	rig.post(`{"source":"BLUETOOTH"}`)
	time.Sleep(time.Second)

	if np := rig.now(); np.Source != "BLUETOOTH" || rig.stoodBy("BLUETOOTH") {
		t.Fatalf("source %q, passed through %v, want BLUETOOTH kept", np.Source, rig.sources())
	}
}

// A power-off inside the hold stands the speaker by at once, and the hold's end leaves it
// there: a wake that follows is not undone either.
func TestAirPlayHoldThenPowerOff(t *testing.T) {
	t.Parallel()

	rig := newAirPlayHoldRig(t, 500*time.Millisecond)
	rig.post(`{"source":"AIRPLAY"}`)
	rig.post(`{"source":"AIRPLAY","event":"stop"}`)

	err := rig.spk.EnterStandby(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if np := rig.now(); np.Source != "STANDBY" {
		t.Fatalf("after power-off: source %q, want STANDBY", np.Source)
	}

	rig.post(`{"source":"BLUETOOTH"}`) // woken onto another source before the hold ends
	time.Sleep(time.Second)

	if np := rig.now(); np.Source != "BLUETOOTH" || rig.stoodBy("BLUETOOTH") {
		t.Fatalf("source %q, passed through %v, want BLUETOOTH kept", np.Source, rig.sources())
	}
}

// An iPhone told to play on itself pauses, tears its stream down and closes its connection.
// The stop took the pause hold; the closed connection (shairport-sync's disc) cuts it to the
// stop hold, so the speaker stands by instead of holding the amp for ten minutes
// (Woonkamer, 2026-12-30).
func TestAirPlaySenderLeftWhilePausedReleases(t *testing.T) {
	t.Parallel()

	rig := newAirPlayHoldRig(t, 100*time.Millisecond)
	rig.srv.SetAirPlayPauseHoldForTest(time.Hour)
	rig.post(`{"source":"AIRPLAY"}`)
	rig.post(`{"source":"AIRPLAY","event":"pause"}`)
	rig.post(`{"source":"AIRPLAY","event":"stop"}`)
	time.Sleep(300 * time.Millisecond)

	if np := rig.now(); np.Source != "AIRPLAY" {
		t.Fatalf("paused, connection open: source %q, want AIRPLAY held", np.Source)
	}

	rig.srv.AirPlaySenderLeft()
	eventually(t, "paused AirPlay released after its sender left", func() bool { return rig.now().Source == "STANDBY" })
}

// A closed connection with nothing on hold changes nothing, and one that comes inside a stop
// hold leaves the sender's begin to cancel it: the first start and the seek still keep the
// session.
func TestAirPlaySenderLeftLeavesTheRestAlone(t *testing.T) {
	t.Parallel()

	rig := newAirPlayHoldRig(t, 500*time.Millisecond)
	rig.srv.SetAirPlayPauseHoldForTest(time.Hour)
	rig.post(`{"source":"AIRPLAY"}`)
	rig.srv.AirPlaySenderLeft() // playing, nothing on hold

	rig.post(`{"source":"AIRPLAY","event":"stop"}`)
	rig.srv.AirPlaySenderLeft() // inside the stop hold
	rig.post(`{"source":"AIRPLAY"}`)

	// Paused and resumed: a disc after the resume's begin finds nothing on hold.
	rig.post(`{"source":"AIRPLAY","event":"pause"}`)
	rig.post(`{"source":"AIRPLAY","event":"stop"}`)
	rig.post(`{"source":"AIRPLAY"}`)
	rig.post(`{"source":"AIRPLAY","event":"play"}`)
	rig.srv.AirPlaySenderLeft()
	time.Sleep(time.Second)

	if np := rig.now(); np.Source != "AIRPLAY" || rig.stoodBy("AIRPLAY") {
		t.Fatalf("source %q, passed through %v, want AIRPLAY throughout", np.Source, rig.sources())
	}
}

// A session whose sender closed its connection ended by itself: the receiver keeps running
// when the speaker leaves AirPlay, as restarting it refused a sender that connected in that
// second. A session that plays, even after a remote-control-only connection of its sender
// closed, one whose stream stopped with its connection still open, or one paused with its
// sender still there has its receiver stopped, as before: that is what lets such a sender go.
func TestAirPlayEndedKeepsTheReceiver(t *testing.T) {
	t.Parallel()

	rig := newAirPlayHoldRig(t, 100*time.Millisecond)
	rig.srv.SetAirPlayPauseHoldForTest(time.Hour)

	rig.post(`{"source":"AIRPLAY"}`)

	if rig.srv.AirPlayEnded() {
		t.Fatal("a session that plays counts as ended")
	}

	rig.post(`{"source":"AIRPLAY","event":"stop"}`)
	eventually(t, "AirPlay released after its stop", func() bool { return rig.now().Source == "STANDBY" })

	if rig.srv.AirPlayEnded() {
		t.Fatal("a stream that stopped with its connection open counts as ended")
	}

	rig.post(`{"source":"AIRPLAY"}`)
	rig.srv.AirPlaySenderLeft()
	rig.post(`{"source":"AIRPLAY","event":"stop"}`)

	if !rig.srv.AirPlayEnded() {
		t.Fatal("a session whose sender left before its stop does not count as ended")
	}

	rig.post(`{"source":"AIRPLAY"}`)
	rig.post(`{"source":"AIRPLAY","event":"pause"}`)
	rig.post(`{"source":"AIRPLAY","event":"stop"}`)

	if rig.srv.AirPlayEnded() {
		t.Fatal("a paused session with its sender still there counts as ended")
	}

	rig.srv.AirPlaySenderLeft()

	if !rig.srv.AirPlayEnded() {
		t.Fatal("a paused session whose sender left does not count as ended")
	}

	rig.post(`{"source":"AIRPLAY"}`)
	rig.srv.AirPlaySenderLeft() // a remote-control-only connection of the sender closed

	if rig.srv.AirPlayEnded() {
		t.Fatal("a session that plays counts as ended after a disc")
	}
}
