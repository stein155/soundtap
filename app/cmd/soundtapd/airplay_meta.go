// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/airplayart"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// AirPlay now-playing metadata. shairport-sync writes a stream of <item> XML blocks to
// its metadata pipe; soundtapd reads them and pushes track/artist to speakerstate so
// /api/now shows the AirPlay track like it does for Spotify. Each metadata bundle is
// bracketed by ssnc mdst/mden; the track fields live in core minm/asar/asal items.
const airplayMetaPipe = "/tmp/shairport-sync-metadata"

// airplayArt keeps the cover of the AirPlay track: a file under /tmp, served at
// /api/airplay/art. A sender that was given the plist metadata feature sends the artwork
// inside the now-playing list (copl); every other one, an iPhone included while the Apple
// Home feature bits are announced, sends it the classic way, as a picture item (PICT).
// shairport-sync is built without its metadata hub, so it keeps no copy of its own.
//
//nolint:gochecknoglobals // process-wide state: the metadata reader fills it, the web server serves it
var airplayArt = airplayart.New("/tmp/soundtap-airplay-art")

type mdItem struct {
	Type string `xml:"type"`
	Code string `xml:"code"`
	Data mdData `xml:"data"`
}

// mdData is an item's payload and how shairport encoded it.
type mdData struct {
	Encoding string `xml:"encoding,attr"`
	Value    string `xml:",chardata"`
}

const (
	// airplayMetaRetry is how long runAirplayMeta waits for shairport to create its pipe.
	airplayMetaRetry = 3 * time.Second
	// airplayMetaSpin is the shortest session a FIFO gives; a quicker EOF means the path
	// is not a FIFO.
	airplayMetaSpin = 100 * time.Millisecond
)

// runAirplayMeta reopens the metadata pipe for the life of ctx (shairport closes its
// write end between sessions, giving EOF) and parses each stream.
func runAirplayMeta(ctx context.Context, speaker *speakerstate.Speaker, log *slog.Logger) {
	path := airplayMetaPipe
	for ctx.Err() == nil {
		file, err := os.OpenFile(path, os.O_RDONLY, 0) // blocks until shairport opens the write end
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(airplayMetaRetry): // pipe not created yet — retry
			}

			continue
		}

		start := time.Now()

		parseAirplayMeta(ctx, file, speaker, log)
		_ = file.Close()
		// Opening a FIFO blocks until a writer appears, so the normal loop is cheap.
		// If the path is not a FIFO (a leftover regular file), open returns instantly
		// and the parse hits EOF instantly — back off so that cannot become a spin.
		if time.Since(start) < airplayMetaSpin && !sleepCtx(ctx, time.Second) {
			return
		}
	}
}

// decodeTag turns shairport's 8-hex-digit type/code (ASCII bytes) into its string, e.g.
// "636f7265" -> "core", "6d696e6d" -> "minm".
func decodeTag(s string) string {
	b, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return ""
	}

	return string(b)
}

// itemPayload returns an item's data, decoding the base64 shairport uses for
// anything that is not plain ASCII.
func itemPayload(it mdItem) string {
	val := it.Data.Value
	if strings.EqualFold(it.Data.Encoding, "base64") {
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(val))
		if err == nil {
			return string(b)
		}
	}

	return val
}

// AirPlay's volume scale, from shairport-sync's metadata/core.c: `pvol` carries
// "airplay_volume,volume,lowest,highest", where airplay_volume runs from 0.00 at
// full scale down to -30.00 at minimum and is linear on the iOS slider. -144.00
// means mute, which clamps to the bottom of the range and so needs no special case.
const (
	airplayVolumeMinDB = -30.0
	airplayVolumeMaxDB = 0.0
	// airplayVolumeTop is the master volume at AirPlay's full scale.
	airplayVolumeTop = 100
)

// airplayVolumePercent maps a `pvol` payload onto our 0..100 master volume.
//
// We keep shairport's ignore_volume_control = "yes" — the mixer must stay the one
// place volume is applied, or AirPlay would attenuate before the mixer does it
// again — so this is the feedback path that makes the sender's slider mean
// something. Without it the AirPlay picker, Control Center and the phone's volume
// keys all move a control that does nothing. (The Home tile's slider stays greyed;
// see ADR 0003.)
func airplayVolumePercent(payload string) (int, bool) {
	first, _, _ := strings.Cut(payload, ",")

	decibels, err := strconv.ParseFloat(strings.TrimSpace(first), 64)
	if err != nil {
		return 0, false
	}

	if decibels < airplayVolumeMinDB {
		decibels = airplayVolumeMinDB
	}

	if decibels > airplayVolumeMaxDB {
		decibels = airplayVolumeMaxDB
	}

	share := (decibels - airplayVolumeMinDB) / (airplayVolumeMaxDB - airplayVolumeMinDB)

	return int(math.Round(share * airplayVolumeTop)), true
}

// airplayRate is the clock of AirPlay's RTP timestamps.
const airplayRate = 44100

// airplayProgressFields are the start, current and end timestamps of a `prgr` payload.
const airplayProgressFields = 3

// airplayProgress reads a `prgr` payload, the "start/current/end" RTP timestamps of the track,
// as position and duration in milliseconds, and whether it parsed. The timestamps are 32
// bits and may wrap.
func airplayProgress(payload string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(payload), "/")
	if len(parts) != airplayProgressFields {
		return 0, 0, false
	}

	var progress [airplayProgressFields]uint32

	for index, p := range parts {
		v, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return 0, 0, false
		}

		progress[index] = uint32(v)
	}

	toMs := func(frames uint32) int {
		return int(uint64(frames) * 1000 / airplayRate) //nolint:gosec // at most 97 million
	}

	return toMs(progress[1] - progress[0]), toMs(progress[2] - progress[0]), true
}

// airplayBundle is the track a metadata bundle names, published at its end.
type airplayBundle struct {
	title, artist, album string
	// rateControl: the sender pauses and resumes with `paus` and `pres` (AirPlay 2), so
	// a flush is a seek, not a pause.
	rateControl bool
	// art is the address of the cover /api/now shows, "" for none.
	art string
}

// airplayItemMax is the most the pipe may hold for one item: the biggest cover the store
// takes, in base64, inside a now-playing list. The decoder keeps a whole item in memory,
// and shairport-sync passes on whatever size a sender posts.
const airplayItemMax = 4 << 20

var errAirplayItemTooBig = errors.New("metadata item over the size limit")

// itemLimitReader fails once more than left bytes were read; parseAirplayMeta resets left
// after each item.
type itemLimitReader struct {
	r    io.Reader
	left int
}

func (l *itemLimitReader) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, errAirplayItemTooBig
	}

	n, err := l.r.Read(p)
	l.left -= n

	return n, err //nolint:wrapcheck // the pipe's own error, EOF included
}

// parseAirplayMeta streams <item> elements and calls SetTrackMeta once per bundle.
func parseAirplayMeta(ctx context.Context, r io.Reader, speaker *speakerstate.Speaker, log *slog.Logger) {
	limited := &itemLimitReader{r: r, left: airplayItemMax}
	dec := xml.NewDecoder(limited)

	var bundle airplayBundle

	for ctx.Err() == nil {
		var item mdItem

		err := dec.Decode(&item)
		if err != nil {
			if errors.Is(err, errAirplayItemTooBig) {
				log.Warn("airplay metadata item dropped", "err", err, "limit", airplayItemMax)
			}

			return // EOF (shairport closed the session), an oversized item or a malformed tail
		}

		limited.left = airplayItemMax

		typ, code := decodeTag(item.Type), decodeTag(item.Code)
		switch typ {
		case "ssnc":
			if !airplaySessionItem(ctx, speaker, code, item, &bundle, log) {
				return
			}
		case "core":
			airplayTrackItem(code, itemPayload(item), &bundle)
		default: // other item types carry nothing the speaker shows
		}
	}
}

// airplaySessionItem handles one of shairport's own (ssnc) items: a bundle's start or
// end, pause and resume, the remote control, progress and volume. It returns false when
// the speaker refused a volume, which ends the stream.
func airplaySessionItem(
	ctx context.Context, speaker *speakerstate.Speaker, code string, item mdItem, bundle *airplayBundle,
	log *slog.Logger,
) bool {
	log.Debug("airplay session item", "code", code)

	switch code {
	case "pbeg", "pend": // a session boundary: the next sender may pause the classic way
		bundle.rateControl = false
		bundle.art = ""

		airplayArt.Clear()
		speaker.SetArt(sourceAirPlay, "") // /api/now must not name the cover just removed
	case "copl": // AirPlay 2: the sender's now-playing info (airplay_plist.go), or the Home tile's MediaRemote
		if !airplayMediaRemote(ctx, itemPayload(item)) {
			airplayNowPlaying(ctx, speaker, itemPayload(item), bundle, log)
		}
	case "PICT": // the cover the classic way; pcst and pcen around it only carry its RTP time
		airplayPicture(speaker, item, bundle, log)
	case "mdst": // metadata bundle start — reset
		bundle.title, bundle.artist, bundle.album = "", "", ""
	case "mden": // metadata bundle end — publish
		if bundle.title != "" || bundle.artist != "" {
			_ = speaker.SetTrackMeta(ctx, sourceAirPlay, bundle.title, bundle.artist, "")
			speaker.SetAlbum(sourceAirPlay, bundle.album)
			log.Info("airplay meta", "title", bundle.title, "artist", bundle.artist)
		}
	case "pfls", "paus", "prsm", "pres", "pffr":
		airplayPauseItem(speaker, code, bundle)
	case "daid", "acre": // the sender's remote control, for the speaker's keys
		airplayRemote.note(code, itemPayload(item))
	case "prgr": // where the track is, on a start, a resume and a seek
		pos, dur, ok := airplayProgress(itemPayload(item))
		if ok {
			speaker.SetPosition(sourceAirPlay, pos, dur)
		}
	case "pvol": // the sender moved its volume slider
		return airplayVolumeItem(ctx, speaker, itemPayload(item), log)
	default: // other session items are not used
	}

	return true
}

// airplayPauseItem follows the sender's pause and resume. A flush pauses too (classic
// AirPlay), but not once the session has used paus or pres: a flush is then a seek.
func airplayPauseItem(speaker *speakerstate.Speaker, code string, bundle *airplayBundle) {
	switch code {
	case "paus":
		bundle.rateControl = true

		speaker.SetPaused(sourceAirPlay, true)
	case "pfls":
		if !bundle.rateControl {
			speaker.SetPaused(sourceAirPlay, true)
		}
	case "pres":
		bundle.rateControl = true

		speaker.SetPaused(sourceAirPlay, false)
	default: // prsm, pffr: audio is flowing again
		speaker.SetPaused(sourceAirPlay, false)
	}
}

// airplayVolumeItem applies the sender's volume slider; false when the speaker refused it.
func airplayVolumeItem(ctx context.Context, speaker *speakerstate.Speaker, payload string, log *slog.Logger) bool {
	// A pvol read after another source took over is stale; it must not
	// move that source's volume. Standby stays open: a session's first
	// pvol can land before the source flips to AIRPLAY.
	src := speaker.StatusSnapshot().Source
	if src != sourceAirPlay && src != "STANDBY" {
		return true
	}

	pct, ok := airplayVolumePercent(payload)
	if !ok {
		return true
	}

	err := speaker.SetVolume(ctx, pct)
	if err != nil {
		return false
	}

	log.Debug("airplay volume", "percent", pct)

	return true
}

// airplayTrackItem keeps a core item's track field for the bundle's end.
func airplayTrackItem(code, val string, bundle *airplayBundle) {
	switch code {
	case "minm": // item name = track title
		bundle.title = val
	case "asar": // artist
		bundle.artist = val
	case "asal": // album
		bundle.album = val
	default: // other core items are not shown
	}
}

// airplayNowPlaying takes the track from an AirPlay 2 /command body. A "replace" update
// starts the track over, anything else adds to it (the sender sends the title, artist
// and album together or one by one). Bodies of any other kind are ignored.
func airplayNowPlaying(
	ctx context.Context, speaker *speakerstate.Speaker, body string, bundle *airplayBundle, log *slog.Logger,
) {
	top, ok := parseBplist([]byte(body))
	cmd, _ := top.(map[string]any)

	params, _ := cmd["params"].(map[string]any)
	if !ok || cmd["type"] != "updateMRNowPlayingInfo" || params["type"] != "npi-text" {
		return
	}

	replace := params["mergePolicy"] == "replace"
	if replace {
		bundle.title, bundle.artist, bundle.album, bundle.art = "", "", "", ""
	}

	info, _ := params["params"].(map[string]any)
	texts := 0

	for key, dst := range map[string]*string{
		"kMRMediaRemoteNowPlayingInfoTitle":  &bundle.title,
		"kMRMediaRemoteNowPlayingInfoArtist": &bundle.artist,
		"kMRMediaRemoteNowPlayingInfoAlbum":  &bundle.album,
	} {
		if val, isStr := info[key].(string); isStr {
			*dst = val
			texts++
		}
	}

	if art, has := info["kMRMediaRemoteNowPlayingInfoArtworkData"]; has {
		if addr := plistAirplayArt(art, log); addr != "" {
			bundle.art = addr
		}
	}

	if replace && bundle.art == "" {
		airplayArt.Clear() // the track the replace ended took its cover with it
	}

	// An update that names no text (the artwork alone, a duration) must not restart the
	// track: SetTrackMeta marks it playing.
	if (replace || texts > 0) && (bundle.title != "" || bundle.artist != "") {
		_ = speaker.SetTrackMeta(ctx, sourceAirPlay, bundle.title, bundle.artist, "")
		speaker.SetAlbum(sourceAirPlay, bundle.album)
		log.Info("airplay meta", "title", bundle.title, "artist", bundle.artist)
	}

	speaker.SetArt(sourceAirPlay, bundle.art)
}

// storeAirplayArt puts a cover a sender handed over in the store and returns its address,
// "" when the store refused it. It logs what arrived, never the picture itself, so a live
// session shows which way a sender delivers its artwork and why none is shown.
func storeAirplayArt(code string, pic []byte, log *slog.Logger) string {
	addr, stored := airplayArt.Put(pic)
	result := "accepted"

	switch kind := http.DetectContentType(pic); {
	case stored:
	case len(pic) > airplayart.MaxBytes:
		result = "rejected: over the size limit"
	case kind != "image/jpeg" && kind != "image/png":
		result = "rejected: not a JPEG or PNG"
	default:
		result = "rejected: not written"
	}

	log.Debug("airplay artwork", "type", "ssnc", "code", code, "length", len(pic), "result", result)

	return addr
}

// plistAirplayArt stores the artwork of a now-playing list, which must be binary data.
func plistAirplayArt(art any, log *slog.Logger) string {
	pic, isData := art.([]byte)
	if !isData {
		log.Debug("airplay artwork", "type", "ssnc", "code", "copl", "length", 0,
			"result", "rejected: not binary data")

		return ""
	}

	return storeAirplayArt("copl", pic, log)
}

// airplayPicture takes the cover from a picture item. A sender without a cover for the
// track sends an empty one, which takes the last track's cover away; a picture the store
// refuses leaves the cover as it was.
func airplayPicture(speaker *speakerstate.Speaker, item mdItem, bundle *airplayBundle, log *slog.Logger) {
	val := strings.TrimSpace(item.Data.Value)

	switch {
	case val == "":
		log.Debug("airplay artwork", "type", "ssnc", "code", "PICT", "length", 0, "result", "empty: cover cleared")

		bundle.art = ""

		airplayArt.Clear()
	case base64.StdEncoding.DecodedLen(len(val)) > airplayart.MaxBytes+base64Slack:
		// Not decoded: a picture this big is refused anyway, and decoding would copy it.
		log.Debug("airplay artwork", "type", "ssnc", "code", "PICT",
			"length", base64.StdEncoding.DecodedLen(len(val)), "result", "rejected: over the size limit")

		return
	default:
		pic, err := base64.StdEncoding.DecodeString(val)
		if err != nil || !strings.EqualFold(item.Data.Encoding, "base64") {
			log.Debug("airplay artwork", "type", "ssnc", "code", "PICT", "length", len(val),
				"result", "rejected: not base64")

			return
		}

		addr := storeAirplayArt("PICT", pic, log)
		if addr == "" {
			return
		}

		bundle.art = addr
	}

	speaker.SetArt(sourceAirPlay, bundle.art)
}

// base64Slack covers the padding and line breaks DecodedLen counts as data; the store's own
// limit is the exact one.
const base64Slack = airplayart.MaxBytes / 16
