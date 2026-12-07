// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

// pictItem is a cover as shairport-sync writes it for a classic sender: the picture item,
// in base64 without line breaks, between its start and end items.
func pictItem(pic []byte) string {
	item := fmt.Sprintf(`<item><type>%s</type><code>%s</code><length>%d</length>`,
		tag("ssnc"), tag("PICT"), len(pic))

	if len(pic) > 0 {
		item += "\n<data encoding=\"base64\">\n" + base64.StdEncoding.EncodeToString(pic) + "</data>"
	}

	return ssncItem("pcst") + item + "</item>\n" + ssncItem("pcen")
}

func testJPEG(size int) []byte {
	return append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte{7}, size-4)...)
}

func playStream(t *testing.T, speaker *speakerstate.Speaker, stream string) string {
	t.Helper()

	ctx := context.Background()
	parseAirplayMeta(ctx, strings.NewReader(stream), speaker, slog.New(slog.DiscardHandler))

	now, err := speaker.NowPlaying(ctx)
	if err != nil {
		t.Fatal(err)
	}

	return now.Art
}

func airplaySpeaker(t *testing.T) *speakerstate.Speaker {
	t.Helper()

	speaker := speakerstate.New()

	err := speaker.SetSource(context.Background(), "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	return speaker
}

// An iPhone that is not given plist metadata sends the cover as a picture item. It reaches
// /api/now as an address, an empty picture takes it away, and so does the session's end.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplayArtworkFromPictureItem(t *testing.T) {
	file := useTempArt(t)
	speaker := airplaySpeaker(t)
	track := ssncItem("mdst") + coreItem("minm", "Titel") + coreItem("asar", "Artiest") + ssncItem("mden")

	art := playStream(t, speaker, track+pictItem(testJPEG(3000)))
	if !strings.HasPrefix(art, airplayart.Path+"?v=") {
		t.Fatalf("art = %q, want the cover's address", art)
	}

	rec := serveArt(art)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() != 3000 {
		t.Fatalf("cover served as %d %q, %d bytes", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	// The next track's title does not take the cover away; its empty picture does.
	if after := playStream(t, speaker, track); after != art {
		t.Fatalf("a title lost the cover: %q", after)
	}

	if after := playStream(t, speaker, pictItem(nil)); after != "" {
		t.Fatalf("an empty picture kept the cover: %q", after)
	}

	_, err := os.Stat(file)
	if err == nil {
		t.Fatal("the cover is still on disk after an empty picture")
	}

	if after := playStream(t, speaker, pictItem(testJPEG(3000))+ssncItem("pend")); after != "" {
		t.Fatalf("/api/now still names the cover after pend: %q", after)
	}

	_, err = os.Stat(file)
	if err == nil {
		t.Fatal("cover left on disk after pend")
	}
}

// A picture that is no JPEG or PNG, one over the store's limit, one over the pipe's limit
// and one that is not base64 are refused. Each belongs to the track that plays now, so
// the last track's cover goes: it must not show for this one.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplayPictureItemRefused(t *testing.T) {
	file := useTempArt(t)
	speaker := airplaySpeaker(t)

	notBase64 := fmt.Sprintf(`<item><type>%s</type><code>%s</code><data encoding="base64">!!!</data></item>`,
		tag("ssnc"), tag("PICT"))

	for name, stream := range map[string]string{
		"not a picture":      pictItem([]byte("<html><script>alert(1)</script></html>")),
		"over the store":     pictItem(testJPEG(airplayart.MaxBytes + 1)),
		"over the pipe item": pictItem(testJPEG(3 * airplayart.MaxBytes)),
		"not base64":         notBase64,
	} {
		if art := playStream(t, speaker, pictItem(testJPEG(3000))); art == "" {
			t.Fatalf("%s: no cover to start from", name)
		}

		if after := playStream(t, speaker, stream); after != "" {
			t.Fatalf("%s: art = %q, want the last track's cover gone", name, after)
		}

		_, err := os.Stat(file)
		if err == nil {
			t.Fatalf("%s: the last track's cover is still on disk", name)
		}
	}

	// The biggest cover the store takes fits in one item.
	if art := playStream(t, speaker, pictItem(testJPEG(airplayart.MaxBytes))); art == "" {
		t.Fatal("a cover of the limit's size was refused")
	}
}

// An item bigger than any cover is read past, not held and not the end of the stream: the
// title and the cover that follow it are used.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplayOversizedItemIsSkipped(t *testing.T) {
	useTempArt(t)

	ctx := context.Background()
	speaker := airplaySpeaker(t)
	track := ssncItem("mdst") + coreItem("minm", "Na de grote") + coreItem("asar", "Artiest") + ssncItem("mden")

	// The session of the review: a cover, then a 6 MiB picture, then the next track's title.
	art := playStream(t, speaker, ssncItem("pbeg")+pictItem(testJPEG(3000))+pictItem(testJPEG(6<<20))+track)
	if art != "" {
		t.Fatalf("art = %q, want the cover gone with the picture that was too big", art)
	}

	if now, _ := speaker.NowPlaying(ctx); now.Track != "Na de grote" || now.Artist != "Artiest" {
		t.Fatalf("the title after an oversized item was lost: %q / %q", now.Track, now.Artist)
	}

	if after := playStream(t, speaker, pictItem(testJPEG(3000))); after == "" {
		t.Fatal("the cover after an oversized item was lost")
	}

	// An oversized now-playing list can only be artwork: the cover goes too.
	big := fmt.Sprintf(`<item><type>%s</type><code>%s</code><length>%d</length>`+
		`<data encoding="base64">%s</data></item>`, tag("ssnc"), tag("copl"), 6<<20, strings.Repeat("A", 8<<20))
	if after := playStream(t, speaker, big+track); after != "" {
		t.Fatalf("art = %q after an oversized now-playing list", after)
	}
}

// The reader can join the pipe halfway an item, and shairport-sync can leave an item
// unfinished: the next item's start drops what came before it, and that item is used.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplayUnfinishedItemDoesNotSwallowTheNext(t *testing.T) {
	useTempArt(t)

	ctx := context.Background()
	speaker := airplaySpeaker(t)
	whole := pictItem(testJPEG(3000))
	tail := whole[len(whole)/2:] // the rest of an item whose start was read by nobody
	unfinished := fmt.Sprintf(`<item><type>%s</type><code>%s</code><length>9000</length>`+
		"\n<data encoding=\"base64\">\n%s", tag("ssnc"), tag("PICT"), strings.Repeat("QUJD", 1000))
	track := ssncItem("mdst") + coreItem("minm", "Titel") + coreItem("asar", "Artiest") + ssncItem("mden")

	art := playStream(t, speaker, tail+unfinished+track+pictItem(testJPEG(3000)))
	if art == "" {
		t.Fatal("the cover after an unfinished item was lost")
	}

	if now, _ := speaker.NowPlaying(ctx); now.Track != "Titel" {
		t.Fatalf("the title after an unfinished item was lost: %q", now.Track)
	}
}

// A cover is not held several times over while it is read: reading the biggest one takes
// about its base64 and its bytes, not a multiple.
//
//nolint:paralleltest // measures allocations
func TestAirplayItemReadIsBounded(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader(pictItem(testJPEG(airplayart.MaxBytes))))

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	item, err := readAirplayItem(reader)
	for err == nil && decodeTag(item.Code) != "PICT" {
		item, err = readAirplayItem(reader)
	}

	runtime.ReadMemStats(&after)

	if err != nil || len(item.data) != airplayart.MaxBytes {
		t.Fatalf("read %d bytes, err %v", len(item.data), err)
	}

	// The base64 (2.8 MiB) and the picture (2 MiB), with room for the reader's own buffers.
	if total := after.TotalAlloc - before.TotalAlloc; total > 6<<20 {
		t.Fatalf("reading a 2 MiB cover allocated %d bytes in all", total)
	}
}

// Each item that carries artwork is logged at debug level with what happened to it.
//
//nolint:paralleltest // swaps the package's cover store
func TestAirplayArtworkIsLogged(t *testing.T) {
	useTempArt(t)

	var out bytes.Buffer

	log := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	stream := pictItem(testJPEG(3000)) + pictItem([]byte("GIF89a")) + pictItem(nil) + coplItem(t, copArtOnly)

	parseAirplayMeta(context.Background(), strings.NewReader(stream), airplaySpeaker(t), log)

	for _, want := range []string{
		`msg="airplay artwork" type=ssnc code=PICT length=3000 result=accepted`,
		`msg="airplay artwork" type=ssnc code=PICT length=6 result="rejected: not a JPEG or PNG"`,
		`msg="airplay artwork" type=ssnc code=PICT length=0 result="empty: cover cleared"`,
		`msg="airplay artwork" type=ssnc code=copl length=48 result=accepted`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("log lacks %s:\n%s", want, out.String())
		}
	}
}
