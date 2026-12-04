// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/airplayart"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// copArtOnly is an update that carries only a PNG cover (made with Python's plistlib).
const copArtOnly = "62706c6973743030d20102030a56706172616d735474797065d30401020506095b6d65726765506f6c696379" +
	"56757064617465" +
	"d107085f10276b4d524d6564696152656d6f74654e6f77506c6179696e67496e666f417274776f726b446174614f1030" +
	"89504e470d0a1a0a01010101010101010101010101010101010101010101010101010101010101010101010101010101" +
	"586e70692d746578745f10167570646174654d524e6f77506c6179696e67496e666f080d1419202c333660939c000000" +
	"0000000101000000000000000b000000000000000000000000000000b5"

// useTempArt points the cover store at a temp file for the test and returns the file.
func useTempArt(t *testing.T) string {
	t.Helper()

	file := filepath.Join(t.TempDir(), "art")
	saved := airplayArt
	airplayArt = airplayart.New(file)

	t.Cleanup(func() { airplayArt = saved })

	return file
}

func playPlist(t *testing.T, speaker *speakerstate.Speaker, bundle *airplayBundle, plistHex string) {
	t.Helper()

	raw, err := hex.DecodeString(plistHex)
	if err != nil {
		t.Fatal(err)
	}

	airplayNowPlaying(context.Background(), speaker, string(raw), bundle, slog.New(slog.DiscardHandler))
}

func serveArt(addr string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	airplayArt.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, addr, http.NoBody))

	return rec
}

// The cover an iPhone sends in its now-playing list reaches /api/now as an address, the
// picture is served from a file, and the next track without a cover does not keep it.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplayArtworkFromCommandPlist(t *testing.T) {
	file := useTempArt(t)
	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	var bundle airplayBundle

	playPlist(t, speaker, &bundle, copFull)

	now, _ := speaker.NowPlaying(ctx)
	if !strings.HasPrefix(now.Art, airplayart.Path+"?v=") {
		t.Fatalf("art = %q, want the cover's address", now.Art)
	}

	rec := serveArt(now.Art)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" ||
		!strings.HasPrefix(rec.Body.String(), "\xff\xd8\xff") {
		t.Fatalf("cover served as %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// A title update keeps the cover; a replace without one takes it away.
	playPlist(t, speaker, &bundle, copUpdate)

	if after, _ := speaker.NowPlaying(ctx); after.Art != now.Art {
		t.Fatalf("an update lost the cover: %q", after.Art)
	}

	playPlist(t, speaker, &bundle, copReplace)

	if after, _ := speaker.NowPlaying(ctx); after.Art != "" || after.Track != "Alleen Titel" {
		t.Fatalf("a replace kept the cover: %q / %q", after.Art, after.Track)
	}

	_, err = os.Stat(file)
	if err == nil {
		t.Fatal("the replaced track's cover is still on disk")
	}
}

// The cover can arrive after the title, alone, and must not restart a paused track.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplayArtworkAloneKeepsPause(t *testing.T) {
	useTempArt(t)

	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	var bundle airplayBundle

	playPlist(t, speaker, &bundle, copReplace)
	speaker.SetPaused(sourceAirPlay, true)
	playPlist(t, speaker, &bundle, copArtOnly)

	now, _ := speaker.NowPlaying(ctx)
	if now.Track != "Alleen Titel" || now.PlayStatus != "PAUSE_STATE" ||
		!strings.HasPrefix(now.Art, airplayart.Path+"?v=") {
		t.Fatalf("now = %q %q art %q", now.Track, now.PlayStatus, now.Art)
	}

	if rec := serveArt(now.Art); rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("content type %q", rec.Header().Get("Content-Type"))
	}
}

// A session's end drops the cover with the session.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplaySessionEndDropsArtwork(t *testing.T) {
	file := useTempArt(t)
	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	stream := coplItem(t, copFull) + ssncItem("pend")
	parseAirplayMeta(ctx, strings.NewReader(stream), speaker, slog.New(slog.DiscardHandler))

	if now, _ := speaker.NowPlaying(ctx); now.Art != "" {
		t.Fatalf("/api/now still names the cover after pend: %q", now.Art)
	}

	_, err = os.Stat(file)
	if err == nil {
		t.Fatal("cover left on disk after pend")
	}
}
