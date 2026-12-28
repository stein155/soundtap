// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package display

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/oled"
)

func newTestManager(t *testing.T, standby bool) (*Manager, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "fb0")

	err := os.WriteFile(path, bytes.Repeat([]byte{7}, oled.Width*oled.Height), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// No New: its background loop steps on its own every second, racing the steps the
	// tests take and writing into the temp dir while it is removed.
	mgr := &Manager{
		fb: oled.NewFramebuffer(path), avail: true,
		standby: func(context.Context) bool { return standby },
		log:     slog.New(slog.NewTextHandler(os.Stderr, nil)),

		mu:             sync.Mutex{},
		standbyFrame:   nil,
		npFrame:        nil,
		npFade:         0,
		overlayFrame:   nil,
		overlayFade:    0,
		transientFrame: nil,
		transientUntil: time.Time{},
		alertFrame:     nil,
		alertUntil:     time.Time{},
		shown:          nil,
		shownFade:      0,
		fullAt:         time.Time{},
		dirty:          false,
		wake:           nil,
		done:           nil,
	}

	return mgr, path
}

// In standby with only the clock to show, the panel is looked at once a second;
// a transient or waking brings it back to paintTick.
func TestStandbyTickAndReturnToFast(t *testing.T) {
	t.Parallel()

	standby := true
	mgr, _ := newTestManager(t, true)
	mgr.standby = func(context.Context) bool { return standby }

	ctx := context.Background()
	if got := mgr.tickEvery(ctx); got != time.Second {
		t.Fatalf("standby clock: tick %v, want 1s", got)
	}

	mgr.SetTransient(Content{Frame: bytes.Repeat([]byte{5}, oled.Width*oled.Height), Fade: 0}, time.Minute)

	if got := mgr.tickEvery(ctx); got != paintTick {
		t.Fatalf("transient in standby: tick %v, want %v", got, paintTick)
	}

	mgr.transientFrame = nil
	standby = false

	if got := mgr.tickEvery(ctx); got != paintTick {
		t.Fatalf("awake: tick %v, want %v", got, paintTick)
	}
}

// At the slow standby tick a new transient (a key press) is painted at once, not up to a
// second later.
func TestNudgePaintsAtOnceInStandby(t *testing.T) {
	t.Parallel()

	mgr, path := newTestManager(t, true)
	mgr.wake = make(chan struct{}, 1)
	mgr.SetStandby(Content{Frame: bytes.Repeat([]byte{9}, oled.Width*oled.Height), Fade: 0})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() { mgr.loop(ctx); close(done) }()

	defer func() { cancel(); <-done }()
	// The tick that paints the clock drops the loop to the 1 s tick; the next one is due
	// a second after that paint, so a paint within half of it can only come from the nudge.
	waitPainted(t, path, mgr.standbyFrame, 10*time.Second)

	transient := bytes.Repeat([]byte{4}, oled.Width*oled.Height)
	mgr.SetTransient(Content{Frame: transient, Fade: 0}, time.Minute)
	waitPainted(t, path, transient, standbyPaintTick/2)
}

func waitPainted(t *testing.T, path string, want []byte, within time.Duration) {
	t.Helper()

	deadline := time.Now().Add(within)

	for {
		if got, _ := os.ReadFile(path); bytes.Equal(got, want) {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("frame not painted within %v", within)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

func TestUnavailableIsNoop(t *testing.T) {
	t.Parallel()

	mgr := New(context.Background(), filepath.Join(t.TempDir(), "missing"), nil,
		slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if mgr.Available() {
		t.Fatal("missing fb reported available")
	}

	mgr.SetStandby(Content{Frame: nil, Fade: 0})
	mgr.SetNowPlaying(Content{Frame: nil, Fade: 0})
	mgr.ClearNowPlaying()
}

func TestTransientOutranksAndRestoresNativeScreen(t *testing.T) {
	t.Parallel()

	mgr, path := newTestManager(t, false)
	mgr.SetNowPlaying(Content{Frame: bytes.Repeat([]byte{9}, oled.Width*oled.Height), Fade: 0})
	mgr.SetTransient(Content{Frame: bytes.Repeat([]byte{11}, oled.Width*oled.Height), Fade: 0}, time.Hour)
	mgr.step(context.Background())

	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, mgr.transientFrame) {
		t.Fatal("transient not drawn over now-playing")
	}

	mgr.mu.Lock()
	mgr.transientUntil = time.Now().Add(-time.Second)
	mgr.mu.Unlock()
	mgr.step(context.Background())

	got, _ = os.ReadFile(path)
	if !bytes.Equal(got, mgr.npFrame) {
		t.Fatal("now-playing not restored after transient")
	}
}

// A held combination's count shows over the boot and setup screens and over a transient,
// and they come back once it ends.
func TestAlertOutranksTheOverlay(t *testing.T) {
	t.Parallel()

	frame := func(b byte) []byte { return bytes.Repeat([]byte{b}, oled.Width*oled.Height) }
	mgr, path := newTestManager(t, true)
	mgr.SetOverlay(Content{Frame: frame(5), Fade: 0})
	mgr.SetTransient(Content{Frame: frame(6), Fade: 0}, time.Hour)
	mgr.SetAlert(Content{Frame: frame(13), Fade: 0}, time.Hour)
	mgr.step(context.Background())

	if got, _ := os.ReadFile(path); !bytes.Equal(got, frame(13)) {
		t.Fatal("the count is not drawn over the setup screen")
	}

	if mgr.tickEvery(context.Background()) != paintTick {
		t.Fatal("a count in standby is not looked at every paint tick")
	}

	mgr.mu.Lock()
	mgr.alertUntil = time.Now().Add(-time.Second)
	mgr.mu.Unlock()
	mgr.step(context.Background())

	if got, _ := os.ReadFile(path); !bytes.Equal(got, frame(5)) {
		t.Fatal("the setup screen did not come back after the count")
	}
}

func TestNativeScreens(t *testing.T) {
	t.Parallel()

	blank := bytes.Repeat([]byte{7}, oled.Width*oled.Height)
	mgr, path := newTestManager(t, true)
	mgr.SetStandby(Content{Frame: bytes.Repeat([]byte{9}, oled.Width*oled.Height), Fade: 0})
	mgr.SetNowPlaying(Content{Frame: bytes.Repeat([]byte{5}, oled.Width*oled.Height), Fade: 0})
	mgr.step(context.Background())

	got, _ := os.ReadFile(path)
	if bytes.Equal(got, blank) || !bytes.Equal(got, mgr.standbyFrame) {
		t.Fatal("standby clock not drawn")
	}

	mgr.standby = func(context.Context) bool { return false }
	mgr.step(context.Background())

	got, _ = os.ReadFile(path)
	if !bytes.Equal(got, mgr.npFrame) {
		t.Fatal("now-playing not drawn")
	}

	mgr.ClearNowPlaying()
	mgr.step(context.Background())

	got, _ = os.ReadFile(path)
	if !bytes.Equal(got, make([]byte, oled.Width*oled.Height)) {
		t.Fatal("panel not dark after now-playing cleared")
	}
}

// An unchanged standby frame is not written again every second: on the ST20 each write
// is an SPI transfer, all night long. After repaintEvery it is, once.
func TestUnchangedFrameRepaintsOnlyAfterRepaintEvery(t *testing.T) {
	t.Parallel()

	mgr, path := newTestManager(t, true)
	mgr.SetStandby(Content{Frame: bytes.Repeat([]byte{9}, oled.Width*oled.Height), Fade: 0})
	mgr.step(context.Background())

	scribble := bytes.Repeat([]byte{3}, oled.Width*oled.Height)

	err := os.WriteFile(path, scribble, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	mgr.fullAt = time.Now().Add(-2 * time.Second)
	mgr.step(context.Background())

	if got, _ := os.ReadFile(path); !bytes.Equal(got, scribble) {
		t.Fatal("unchanged frame written again after 2 s")
	}

	mgr.fullAt = time.Now().Add(-repaintEvery)
	mgr.step(context.Background())

	if got, _ := os.ReadFile(path); !bytes.Equal(got, mgr.standbyFrame) {
		t.Fatal("unchanged frame not written again after repaintEvery")
	}
}

// With the standby clock off nothing is wanted in standby: the panel goes dark rather
// than back to a frame of ours from before, such as the boot screen's "Connecting…".
func TestStandbyWithoutClockGoesDark(t *testing.T) {
	t.Parallel()

	mgr, path := newTestManager(t, true)
	connecting := bytes.Repeat([]byte{3}, oled.Width*oled.Height)
	mgr.SetOverlay(Content{Frame: connecting, Fade: 0})
	mgr.step(context.Background())
	mgr.ClearOverlay()
	mgr.SetNowPlaying(Content{Frame: bytes.Repeat([]byte{5}, oled.Width*oled.Height), Fade: 0})
	mgr.standby = func(context.Context) bool { return false }
	mgr.step(context.Background())

	mgr.standby = func(context.Context) bool { return true }
	mgr.step(context.Background())

	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, make([]byte, oled.Width*oled.Height)) {
		t.Fatalf("standby without a clock left %v on the panel, want it dark", got[:4])
	}
}

// A fade of the same frame is drawn: on the framebuffer the frame dims, on the ST20's
// spidev only the contrast command goes out (oled.DrawFaded).
func TestFadeOfTheSameFrameIsDrawn(t *testing.T) {
	t.Parallel()

	mgr, path := newTestManager(t, false)
	mgr.SetNowPlaying(Content{Frame: bytes.Repeat([]byte{200}, oled.Width*oled.Height), Fade: 0})
	mgr.step(context.Background())

	mgr.SetNowPlaying(Content{Frame: bytes.Repeat([]byte{200}, oled.Width*oled.Height), Fade: 0.5})
	mgr.step(context.Background())

	got, _ := os.ReadFile(path)
	if len(got) != oled.Width*oled.Height || got[0] != 100 {
		t.Fatalf("faded frame starts with %d, want 100", got[0])
	}
}

func TestFailedWakeRetriesEvenAfterRevert(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, black := range []bool{false, true} {
		mgr, path := newTestManager(t, true)

		prior := bytes.Repeat([]byte{37}, oled.Width*oled.Height)
		if black {
			clear(prior)
		} else {
			mgr.SetStandby(Content{Frame: prior, Fade: 0})
		}

		mgr.step(ctx)

		err := os.Remove(path)
		if err != nil {
			t.Fatal(err)
		}

		err = os.Mkdir(path, 0o700)
		if err != nil {
			t.Fatal(err)
		}

		mgr.SetOverlay(Content{Frame: bytes.Repeat([]byte{255}, len(prior)), Fade: 0.5})
		mgr.step(ctx)

		if !mgr.dirty {
			t.Fatal("failed write not recorded")
		}

		err = os.Remove(path)
		if err != nil {
			t.Fatal(err)
		}

		mgr.SetOverlay(Content{Frame: nil, Fade: 0})
		mgr.step(ctx)

		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, prior) || mgr.dirty {
			t.Fatalf("revert to black=%v failed: %v", black, err)
		}
	}
}

func TestMovingFrameCannotPostponeRepair(t *testing.T) {
	t.Parallel()
	mgr, _ := newTestManager(t, true)
	ctx := context.Background()

	for index := range 3 {
		mgr.SetStandby(Content{Frame: bytes.Repeat([]byte{byte(index)}, oled.Width*oled.Height), Fade: 0})
		before := mgr.fullAt
		mgr.step(ctx)

		if mgr.fullAt.Equal(before) != (index == 1) {
			t.Fatalf("unexpected full refresh at frame %d", index)
		}

		if index == 1 {
			mgr.fullAt = time.Now().Add(-repaintEvery)
		}
	}
}

func TestBlackRepaintPreservesSplashAndWaitsForExpiry(t *testing.T) {
	t.Parallel()

	mgr, path := newTestManager(t, true)
	ctx := context.Background()
	mgr.step(ctx)

	if !mgr.fullAt.IsZero() {
		t.Fatal("empty startup replaced the boot frame")
	}

	bright := bytes.Repeat([]byte{255}, oled.Width*oled.Height)
	mgr.SetOverlay(Content{Frame: bright, Fade: 0})
	mgr.step(ctx)
	mgr.ClearOverlay()
	mgr.step(ctx)

	for range 2 {
		err := os.WriteFile(path, bright, 0o600)
		if err != nil {
			t.Fatal(err)
		}

		mgr.step(ctx)

		if got, _ := os.ReadFile(path); !bytes.Equal(got, bright) {
			t.Fatal("black repainted before expiry")
		}

		mgr.fullAt = time.Now().Add(-repaintEvery)
		mgr.step(ctx)

		if got, _ := os.ReadFile(path); !bytes.Equal(got, make([]byte, len(bright))) {
			t.Fatal("black was not restored on expiry")
		}
	}
}
