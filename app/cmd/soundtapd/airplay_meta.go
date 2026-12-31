// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/airplayart"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// AirPlay now-playing metadata. shairport-sync writes a stream of <item> XML blocks to
// its metadata pipe; soundtapd reads them and pushes track/artist to speakerstate so
// /api/now shows the AirPlay track like it does for Spotify. Each metadata bundle is
// bracketed by ssnc mdst/mden; the track fields live in core minm/asar/asal items.
const airplayMetaPipe = "/tmp/shairport-sync-metadata"

// airplayArtFile keeps the cover of the AirPlay track, served at /api/airplay/art.
const airplayArtFile = "/tmp/soundtap-airplay-art"

// airplaySinks is where the metadata reader puts what is not the track itself.
type airplaySinks struct {
	// covers keeps the cover of the AirPlay track. A sender that was given the plist
	// metadata feature sends the artwork inside the now-playing list (copl); every other
	// one, an iPhone included while the Apple Home feature bits are announced, sends it
	// the classic way, as a picture item (PICT). shairport-sync is built without its
	// metadata hub, so it keeps no copy of its own.
	covers *airplayart.Store
	// remote is the sender's remote control, for the speaker's keys.
	remote *dacpRemote
	// volume sets the sender's slider: the web server's, which steps a stereo pair's
	// partner too. Nil sets this speaker alone.
	volume senderVolume
	// left tells the web server that the session's sender closed its connection
	// (web.Server.AirPlaySenderLeft). Nil tells no one.
	left func()
	// busSound counts the reads off the bus that carried sound (audio.Health's
	// BusNonzeroBlocks), for a flush that may be a seek. Nil without a Mixer.
	busSound func() uint64
}

// senderVolume sets the level a sender asked for with set, the speaker's own setter for
// that sender (web.Server.SenderVolume).
type senderVolume func(ctx context.Context, level int, set func(context.Context, int) error) error

// apply sets level with set, through v once it is wired.
func (v senderVolume) apply(ctx context.Context, level int, set func(context.Context, int) error) error {
	if v == nil {
		return set(ctx, level)
	}

	return v(ctx, level, set)
}

// newAirplaySinks is the one cover store and remote of the daemon.
func newAirplaySinks() airplaySinks {
	return airplaySinks{covers: airplayart.New(airplayArtFile), remote: new(dacpRemote)}
}

// mdItem is one item of the metadata pipe: its type and code as shairport-sync writes them
// (hex), and its data, decoded.
type mdItem struct {
	Type, Code string
	data       []byte
	// length is the size of the data as shairport-sync states it.
	length int
	// over: the item was bigger than airplayItemMax and its data was skipped.
	over bool
	// bad: the data was not the base64 it claimed to be.
	bad bool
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
func runAirplayMeta(ctx context.Context, speaker *speakerstate.Speaker, sinks airplaySinks, log *slog.Logger) {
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

		parseAirplayMeta(ctx, file, speaker, sinks, log)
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

// itemPayload returns an item's data as text.
func itemPayload(it mdItem) string {
	return string(it.data)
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
// keys all move a control that does nothing.
func airplayVolumePercent(payload string) (int, bool) {
	first, _, _ := strings.Cut(payload, ",")

	decibels, err := strconv.ParseFloat(strings.TrimSpace(first), 64)
	if err != nil || math.IsNaN(decibels) { // "nan" parses, but names no level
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
	airplaySinks

	title, artist, album string
	// rateControl: the sender pauses and resumes with `paus` and `pres` (AirPlay 2), so
	// a flush is a seek, not a pause.
	rateControl bool
	// art is the address of the cover /api/now shows, "" for none.
	art string
	// sender is the address of the sender that set the session's stream up, "" for none.
	sender string
	// pauseItems counts the pause items and session boundaries: a flush's watch for sound
	// ends at the next one (watchFlush).
	pauseItems atomic.Uint64
}

// airplayItemMax is the most of one item that is kept: the biggest cover the store takes,
// in base64, and what a now-playing list puts around it. shairport-sync passes on whatever
// size a sender posts; what is over the limit is read past, not held.
const (
	airplayItemMax  = (airplayart.MaxBytes+2)/3*4 + airplayItemRoom //nolint:mnd // base64: 4 characters for 3 bytes
	airplayItemRoom = 64 << 10
	// airplayItemHead is what is kept of an item over the limit: its type, code and length.
	airplayItemHead = 256
)

// The markers of the pipe's format.
const (
	itemStart     = "<item>"
	itemEnd       = "</item>"
	itemLengthEnd = "</length>"
)

// readAirplayItem reads the next item of the pipe, up to its </item>. It never holds more
// than airplayItemMax: of a bigger item only the head is kept and the rest is read past, so
// the items after it are still read. An item's start drops whatever came before it, which
// is the tail of an item the reader joined halfway or one shairport-sync left unfinished.
func readAirplayItem(reader *bufio.Reader) (mdItem, error) {
	var (
		raw, end []byte
		over     bool
	)

	for {
		chunk, err := reader.ReadSlice('>') // every tag ends a chunk; a long one comes in parts
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return mdItem{}, err //nolint:wrapcheck // the pipe's own error, EOF included
		}

		end = append(end, chunk...)
		if len(end) > len(itemEnd) {
			end = append(end[:0], end[len(end)-len(itemEnd):]...)
		}

		if bytes.HasSuffix(end, []byte(itemStart)) {
			raw, over = append(raw[:0], itemStart...), false

			continue
		}

		if !over && len(raw)+len(chunk) > airplayItemMax {
			raw, over = bytes.Clone(raw[:min(len(raw), airplayItemHead)]), true
		}

		if !over {
			raw = appendItemChunk(raw, chunk)
		}

		if string(end) == itemEnd && over {
			item := parseAirplayHead(raw)
			item.over = true

			return item, nil
		}

		if string(end) == itemEnd {
			return parseAirplayItem(raw), nil
		}
	}
}

// appendItemChunk adds chunk to an item. After the head's length it makes room for the data
// that announces, so that a cover is not copied several times while it grows. The length
// is the sender's word: it only sizes the buffer when the item would fit the limit.
func appendItemChunk(raw, chunk []byte) []byte {
	raw = append(raw, chunk...)
	if !bytes.HasSuffix(chunk, []byte(itemLengthEnd)) {
		return raw
	}

	length, err := strconv.Atoi(string(tagText(raw, "length")))
	if err != nil || length <= 0 || length > airplayart.MaxBytes+airplayItemRoom {
		return raw
	}

	room := base64.StdEncoding.EncodedLen(length) + airplayItemHead
	if len(raw)+room > airplayItemMax {
		return raw
	}

	// Not slices.Grow: a race build allocates its argument a second time.
	grown := make([]byte, len(raw), len(raw)+room)
	copy(grown, raw)

	return grown
}

// tagText is the text between <name> and </name> in raw, nil without them.
func tagText(raw []byte, name string) []byte {
	_, rest, _ := bytes.Cut(raw, []byte("<"+name+">"))
	text, _, _ := bytes.Cut(rest, []byte("</"+name+">"))

	return text
}

// parseAirplayHead takes the type, code and stated length out of an item's head.
func parseAirplayHead(raw []byte) mdItem {
	item := mdItem{
		Type: string(tagText(raw, "type")), Code: string(tagText(raw, "code")),
	}
	item.length, _ = strconv.Atoi(string(tagText(raw, "length")))

	return item
}

// parseAirplayItem takes the type, code and data out of an item as shairport-sync writes it:
// <item><type>hex</type><code>hex</code><length>n</length><data encoding="base64">...</data></item>,
// the data element only when there is data.
func parseAirplayItem(raw []byte) mdItem {
	item := parseAirplayHead(raw)

	_, rest, found := bytes.Cut(raw, []byte("<data"))
	if !found {
		return item
	}

	attr, body, _ := bytes.Cut(rest, []byte(">"))
	body, _, _ = bytes.Cut(body, []byte("</data>"))
	body = bytes.TrimSpace(body)

	if !bytes.Contains(attr, []byte("base64")) {
		item.data = bytes.Clone(body) // raw is let go

		return item
	}

	data := make([]byte, base64.StdEncoding.DecodedLen(len(body)))

	size, err := base64.StdEncoding.Decode(data, body)
	if err != nil {
		item.bad = true

		return item
	}

	item.data = data[:size]

	return item
}

// parseAirplayMeta streams <item> elements and calls SetTrackMeta once per bundle.
func parseAirplayMeta(
	ctx context.Context, r io.Reader, speaker *speakerstate.Speaker, sinks airplaySinks, log *slog.Logger,
) {
	reader := bufio.NewReader(r)
	bundle := airplayBundle{airplaySinks: sinks}

	for ctx.Err() == nil {
		item, err := readAirplayItem(reader)
		if err != nil {
			return // EOF (shairport closed the session) or an unfinished tail
		}

		typ, code := decodeTag(item.Type), decodeTag(item.Code)
		if item.over && code != "PICT" && code != "copl" { // those two say so themselves
			log.Warn("airplay metadata item dropped", "type", typ, "code", code, "limit", airplayItemMax)

			continue
		}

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
		bundle.pauseItems.Add(1)
		bundle.art = ""

		bundle.covers.Clear()
		speaker.SetArt(sourceAirPlay, "") // /api/now must not name the cover just removed
	case "copl": // AirPlay 2: the sender's now-playing info (airplay_plist.go), or the Home tile's MediaRemote
		airplayCommandItem(ctx, speaker, item, bundle, log)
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
	case "conn", "disc": // a sender set a stream up, or an AirPlay 2 connection closed
		airplaySenderItem(code, itemPayload(item), bundle)
	case "daid", "acre": // the sender's remote control, for the speaker's keys
		bundle.remote.note(code, itemPayload(item))
	case "prgr": // where the track is, on a start, a resume and a seek
		pos, dur, ok := airplayProgress(itemPayload(item))
		if ok {
			speaker.SetPosition(sourceAirPlay, pos, dur)
		}
	case "pvol": // the sender moved its volume slider
		return airplayVolumeItem(ctx, speaker, bundle.volume, itemPayload(item), log)
	default: // other session items are not used
	}

	return true
}

// airplaySenderItem keeps the address of the sender that set the stream up (conn: AirPlay 2
// at its SETUP, classic at its ANNOUNCE) and tells the web server when a connection from it
// closed (disc). shairport-sync sends disc when a connection's event channel is gone, so only
// for an AirPlay 2 sender; another device's connection has another address.
func airplaySenderItem(code, addr string, bundle *airplayBundle) {
	switch {
	case code == "conn":
		bundle.sender = addr
	case addr != "" && addr == bundle.sender && bundle.left != nil:
		bundle.left()
	default: // another device's connection, or no session
	}
}

// airplayPauseItem follows the sender's pause and resume. A flush pauses too (classic
// AirPlay), but not once the session has used paus or pres: a flush is then a seek. A sender
// that seeks with a flush alone, sending no pause or resume (OwnTone, Music Assistant), is
// seen playing again once its sound comes back (watchFlush).
func airplayPauseItem(speaker *speakerstate.Speaker, code string, bundle *airplayBundle) {
	bundle.pauseItems.Add(1)

	switch code {
	case "paus":
		bundle.rateControl = true

		speaker.SetPaused(sourceAirPlay, true)
	case "pfls":
		if !bundle.rateControl {
			speaker.SetPaused(sourceAirPlay, true)
			bundle.watchFlush(speaker)
		}
	case "pres":
		bundle.rateControl = true

		speaker.SetPaused(sourceAirPlay, false)
	default: // prsm, pffr: audio is flowing again
		speaker.SetPaused(sourceAirPlay, false)
	}
}

// The watch after a flush: what is read off the bus in its first airplayFlushSettle may still
// be the stream from before it; sound of at least airplayFlushSound blocks after that, within
// airplayFlushWatch, is the stream going on after a seek. A paused stream sends none.
const (
	airplayFlushSettle = 500 * time.Millisecond
	airplayFlushWatch  = 5 * time.Second
	airplayFlushPoll   = 100 * time.Millisecond
	airplayFlushSound  = 5 // 100 ms
)

// watchFlush shows the session playing again when sound comes off the bus after the flush
// just seen, unless another pause item or a session boundary comes first.
func (b *airplayBundle) watchFlush(speaker *speakerstate.Speaker) {
	sound := b.busSound
	if sound == nil {
		return
	}

	item := b.pauseItems.Load()

	goSafe("airplayFlush", func() {
		time.Sleep(airplayFlushSettle)

		base := sound()

		for end := time.Now().Add(airplayFlushWatch); time.Now().Before(end) && b.pauseItems.Load() == item; {
			time.Sleep(airplayFlushPoll)

			if sound()-base >= airplayFlushSound && b.pauseItems.Load() == item {
				speaker.SetPaused(sourceAirPlay, false)

				return
			}
		}
	})
}

// airplayVolumeItem applies the sender's volume slider; false when the speaker refused it.
func airplayVolumeItem(
	ctx context.Context, spk *speakerstate.Speaker, volume senderVolume, payload string, log *slog.Logger,
) bool {
	// A pvol read after another source took over is stale; it must not
	// move that source's volume. Standby stays open: a session's first
	// pvol can land before the source flips to AIRPLAY.
	src := spk.StatusSnapshot().Source
	if src != sourceAirPlay && src != "STANDBY" {
		return true
	}

	pct, ok := airplayVolumePercent(payload)
	if !ok {
		return true
	}

	err := volume.apply(speakerstate.WithOrigin(ctx, "airplay", ""), pct, spk.SetVolume)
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

	art, hasArt := info["kMRMediaRemoteNowPlayingInfoArtworkData"]
	if hasArt {
		bundle.art = plistAirplayArt(bundle.covers, art, log) // "" when refused: not the last track's cover
	}

	if (replace || hasArt) && bundle.art == "" {
		bundle.covers.Clear() // the track the replace ended took its cover with it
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
func storeAirplayArt(covers *airplayart.Store, code string, pic []byte, log *slog.Logger) string {
	addr, stored := covers.Put(pic)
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
func plistAirplayArt(covers *airplayart.Store, art any, log *slog.Logger) string {
	pic, isData := art.([]byte)
	if !isData {
		log.Debug("airplay artwork", "type", "ssnc", "code", "copl", "length", 0,
			"result", "rejected: not binary data")

		return ""
	}

	return storeAirplayArt(covers, "copl", pic, log)
}

// airplayCommandItem handles an AirPlay 2 /command body: the Home tile's MediaRemote or the
// sender's now-playing list. Only artwork makes one bigger than the limit, and that
// artwork is refused as any other.
func airplayCommandItem(
	ctx context.Context, speaker *speakerstate.Speaker, item mdItem, bundle *airplayBundle, log *slog.Logger,
) {
	if item.over {
		log.Debug("airplay artwork", "type", "ssnc", "code", "copl", "length", item.length,
			"result", "rejected: over the size limit")

		bundle.art = ""

		bundle.covers.Clear()
		speaker.SetArt(sourceAirPlay, "")

		return
	}

	if !airplayMediaRemote(ctx, itemPayload(item)) {
		airplayNowPlaying(ctx, speaker, itemPayload(item), bundle, log)
	}
}

// airplayPicture takes the cover from a picture item. A picture belongs to the track that
// plays now, so one that cannot be shown takes the last track's cover away, as the empty
// picture does that a sender sends for a track without a cover.
func airplayPicture(speaker *speakerstate.Speaker, item mdItem, bundle *airplayBundle, log *slog.Logger) {
	result := ""

	switch {
	case item.over:
		result = "rejected: over the size limit"
	case item.bad:
		result = "rejected: not base64"
	case len(item.data) == 0:
		result = "empty: cover cleared"
	default:
		bundle.art = storeAirplayArt(bundle.covers, "PICT", item.data, log)
	}

	if result != "" {
		log.Debug("airplay artwork", "type", "ssnc", "code", "PICT", "length", item.length, "result", result)

		bundle.art = ""
	}

	if bundle.art == "" {
		bundle.covers.Clear()
	}

	speaker.SetArt(sourceAirPlay, bundle.art)
}
