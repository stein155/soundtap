// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/web/firmware"
)

// A Wireless Link accepts notification volumes up to 100 while every other model stops at
// 70. The mixer turns that into a gain by dividing, so the ceiling has to travel with the
// volume: dividing a 100 by a hard-coded 70 gives 1.43 and clips the chime against full
// scale, which is the opposite of what a louder setting is for.
func TestNotificationCarriesTheCeilingItWasClampedTo(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name    string
		model   string
		volume  int
		wantVol int
		wantMax int
	}{
		{"wla takes the full range", "wla", 100, 100, 100},
		{"wla mid", "wla", 85, 85, 100},
		{"other models stop at 70", "st10", 100, 70, 70},
		{"floor applies everywhere", "wla", 3, 10, 100},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			srv := testServer()
			srv.fw = firmware.New(nil, "")
			srv.fw.SetModel(func() (string, error) { return testCase.model, nil })

			if got := srv.notificationVolume(testCase.volume); got != testCase.wantVol {
				t.Fatalf("volume = %d, want %d", got, testCase.wantVol)
			}

			if got := srv.notificationVolumeMax(); got != testCase.wantMax {
				t.Fatalf("ceiling = %d, want %d", got, testCase.wantMax)
			}
		})
	}
}

// A clip upload is read whole into memory, so a second one while the first is still
// arriving is turned away rather than read beside it.
func TestClipUploadsAreReadOneAtATime(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.clipUpload.Lock()
	rec := httptest.NewRecorder()
	clip := strings.NewReader("ID3")
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/speaker/notify", clip)
	req.Header.Set("Content-Type", "audio/mpeg")
	srv.speakerNotify(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("upload during an upload = %d, want 503", rec.Code)
	}

	srv.audioMu.Lock()
	defer srv.audioMu.Unlock()

	if len(srv.audioClips) != 0 {
		t.Fatalf("refused upload left %d clips", len(srv.audioClips))
	}
}

// Uploaded clips are held in RAM for minutes, on a daemon with a 40 MiB memory limit:
// together they never hold more than notifyClipBudget, the oldest going first, and the
// newest clip is always kept.
func TestUploadedClipsStayWithinTheirByteBudget(t *testing.T) {
	t.Parallel()

	if notifyAudioMax > notifyClipBudget {
		t.Fatalf("a clip at the cap (%d) cannot fit the budget (%d)", notifyAudioMax, notifyClipBudget)
	}

	srv := testServer()

	names := make([]string, 0, 5)
	for range 5 {
		names = append(names, srv.storeClip(make([]byte, notifyAudioMax), "audio/wav"))
	}

	srv.audioMu.Lock()
	defer srv.audioMu.Unlock()

	if held := heldClipBytes(srv.audioClips); held > notifyClipBudget {
		t.Fatalf("clips hold %d bytes, budget %d", held, notifyClipBudget)
	}

	if srv.audioClips[names[len(names)-1]] == nil {
		t.Fatal("the newest clip was evicted")
	}

	if srv.audioClips[names[0]] != nil {
		t.Fatal("the oldest clip outlived the budget")
	}
}

// A clip is held at its own size: an upload with a Content-Length is read straight into
// that, one without is trimmed after io.ReadAll grew its buffer. One over the cap is
// refused before a byte of it is read.
func TestUploadedClipIsHeldAtItsOwnSize(t *testing.T) {
	t.Parallel()

	const size = 300 << 10

	for _, testCase := range []struct {
		name   string
		length int64
	}{
		{"with Content-Length", size},
		{"chunked", -1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			srv := testServer()

			srv.notifyBase = "http://127.0.0.1:8000"
			srv.backend = speakerstate.New()
			srv.fw = firmware.New(nil, "")
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/speaker/notify",
				strings.NewReader(strings.Repeat("a", size)))
			req.ContentLength = testCase.length
			req.Header.Set("Content-Type", "audio/mpeg")

			rec := httptest.NewRecorder()
			srv.speakerNotify(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("upload = %d %q", rec.Code, rec.Body.String())
			}

			srv.audioMu.Lock()
			defer srv.audioMu.Unlock()

			for _, c := range srv.audioClips {
				if len(c.data) != size || cap(c.data) > size+size/8 {
					t.Fatalf("clip len %d cap %d, want %d held at about its size", len(c.data), cap(c.data), size)
				}
			}
		})
	}

	srv := testServer()

	srv.notifyBase = "http://127.0.0.1:8000"
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/speaker/notify",
		strings.NewReader("ID3"))
	req.ContentLength = notifyAudioMax + 1
	req.Header.Set("Content-Type", "audio/mpeg")

	rec := httptest.NewRecorder()
	srv.speakerNotify(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("upload over the cap = %d, want 413", rec.Code)
	}
}
