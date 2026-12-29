// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // RFC 4122 version 5 UUIDs are SHA-1 by definition
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	_ "image/jpeg" // artwork sizes
	_ "image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/stein155/soundtap/app/internal/mediaremote"
	"github.com/stein155/soundtap/app/internal/nowplaying"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/spotify"
)

// The Apple Home tile and Control Center show and steer what the speaker plays from its own
// sources (radio presets, Spotify, Bluetooth, DLNA) through MediaRemote (ADR 0139).
// shairport-sync carries the transport (os/package/soundtap-shairport-sync): it advertises
// status flag 0x800 while mrpPipe says so, which makes iOS open a relay stream, passes what
// iOS sends on to the metadata pipe ('copl', airplayMediaRemote) and posts what this bridge
// writes to mrpPipe to every relay stream.

const (
	mrpPipe       = "/tmp/shairport-sync-mrp"
	mrpPipeMode   = 0o644 // shairport-sync's user reads it
	mrpRetry      = 2 * time.Second
	mrpPoll       = 2 * time.Second // track and art changes do not fire Changed
	mrpQueue      = 16
	mrpArtMax     = 256 << 10 // well under shairport-sync's 1 MiB frame cap, with the rest of the state
	mrpArtTimeout = 5 * time.Second
	mrpDrift      = 3.0 // seconds the position may drift before the state is sent again
	mrpFrameHead  = 5   // kind byte and big-endian length
	percent       = 100
	// cfEpoch is 2001-01-01 UTC, the epoch of CFAbsoluteTime, in Unix seconds.
	cfEpoch = 978307200
)

// Frame kinds on mrpPipe.
const (
	mrpFlag    = 'F' // one byte: 1 advertises the relay flag, 0 clears it
	mrpMessage = 'M' // MediaRemote messages for every relay stream
)

//nolint:gochecknoglobals // set once at start-up; the metadata reader hands it what iOS sends
var airplayMRP atomic.Pointer[mrpBridge]

var errNoCommand = errors.New("not available for this source")

// mrpSpeaker is what the bridge needs from the speaker.
type mrpSpeaker interface {
	Info(ctx context.Context) (*speaker.Info, error)
	StatusSnapshot() speakerstate.StatusSnapshot
	Changed() <-chan struct{}
	Presets(ctx context.Context) ([]speaker.Preset, error)
	SelectedSlot() int
	PlayPreset(ctx context.Context, slot int) error
	Key(ctx context.Context, key string) error
	SetHeardVolume(ctx context.Context, level int) error // the tile was shown Output()
	Position() (source string, posMs, durMs int)
}

type seekFunc func(ctx context.Context, to time.Duration) error

type mrpBridge struct {
	spk  mrpSpeaker
	now  func(ctx context.Context) (*speaker.NowPlaying, error) // enriched now playing
	seek map[string]seekFunc
	art  func(ctx context.Context, url string) []byte
	log  *slog.Logger
	// volume sets the tile's slider, as the metadata reader's does (airplaySinks.volume).
	volume senderVolume

	relay       atomic.Bool   // the flag shairport should advertise
	flagChanged chan struct{} // wakes the pipe writer to send the flag
	out         chan []byte   // frames for mrpPipe

	idle atomic.Int64 // the preset slot the tile offers in standby: the last one played

	mu      sync.Mutex         // one state build at a time
	last    *mediaremote.State // nil until a state went out
	lastAt  time.Time
	artURL  string
	artData []byte
}

func newMRPBridge(
	spk *speakerstate.Speaker, enr *nowplaying.Enricher, spot *spotify.Client, seekUPnP seekFunc, log *slog.Logger,
) *mrpBridge {
	client := &http.Client{Transport: safehttp.SafeTransport(), Timeout: mrpArtTimeout}
	seekSpotify := func(ctx context.Context, to time.Duration) error {
		return spot.Seek(ctx, int(to.Milliseconds()))
	}

	return newBridge(spk, enr.NowPlaying, map[string]seekFunc{sourceSpotify: seekSpotify, sourceUPnP: seekUPnP},
		func(ctx context.Context, url string) []byte { return fetchArt(ctx, client, url) }, log)
}

func newBridge(
	spk mrpSpeaker, now func(ctx context.Context) (*speaker.NowPlaying, error), seek map[string]seekFunc,
	art func(ctx context.Context, url string) []byte, log *slog.Logger,
) *mrpBridge {
	return &mrpBridge{
		spk: spk, now: now, seek: seek, art: art, log: log,
		flagChanged: make(chan struct{}, 1),
		out:         make(chan []byte, mrpQueue),
	}
}

// Run keeps the relay flag and the tile's state current until ctx ends.
func (b *mrpBridge) Run(ctx context.Context) {
	go b.writePipe(ctx)

	tick := time.NewTicker(mrpPoll)
	defer tick.Stop()

	for ctx.Err() == nil {
		changed := b.spk.Changed()
		b.refresh(ctx, false, "")

		select {
		case <-ctx.Done():
		case <-changed:
		case <-tick.C:
		}
	}
}

// relaySource reports whether the tile should show the speaker: it plays one of its own
// sources or stands by, when the tile offers a preset to start. An AirPlay sender shows its
// own now playing.
func relaySource(snap *speakerstate.StatusSnapshot) bool {
	switch snap.Source {
	case "", sourceAirPlay, "INVALID_SOURCE":
		return false
	default:
		return true
	}
}

func standingBy(snap *speakerstate.StatusSnapshot) bool {
	return snap.Standby || snap.Source == sourceStandby
}

// refresh sends the relay flag when it changes and the state when it differs from what was
// last sent, or always when iOS asked for it. reqID answers a GET_STATE or
// PLAYBACK_QUEUE_REQUEST: iOS takes the cover after next or previous only from the SET_STATE
// that carries its request's identifier, so every answer carries it.
//
//nolint:revive // flag-parameter: asked is whether iOS waits on this state
func (b *mrpBridge) refresh(ctx context.Context, asked bool, reqID string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snap := b.spk.StatusSnapshot()

	relayOn := relaySource(&snap)
	if b.relay.Swap(relayOn) != relayOn {
		b.log.Info("home tile", "relay", relayOn)

		select { // the pipe writer sends the flag's current value; one wake-up is enough
		case b.flagChanged <- struct{}{}:
		default:
		}
	}

	if !relayOn {
		return
	}

	// A failed download during startup must not suppress the cover on
	// every subsequent read. Keep background polls from retrying it.
	if asked && len(b.artData) == 0 {
		b.artURL = ""
	}

	state, err := b.state(ctx)
	if err != nil {
		return
	}

	if !asked && b.last != nil && sameState(b.last, &state, time.Since(b.lastAt).Seconds()) {
		return
	}

	b.last, b.lastAt = &state, time.Now()
	b.queue(mediaremote.States(reqID, b.device(ctx), &state, cfNow()))
}

//nolint:revive // flag-parameter: the flag is the wire byte
func flagByte(relayOn bool) byte {
	if relayOn {
		return 1
	}

	return 0
}

// sameState compares two states, allowing the position to have moved on by itself.
func sameState(prev, next *mediaremote.State, since float64) bool {
	want := prev.Elapsed
	if prev.Playing {
		want += since
	}

	if math.Abs(next.Elapsed-want) > mrpDrift {
		return false
	}

	left, right := *prev, *next
	left.Elapsed, right.Elapsed = 0, 0
	left.Art, right.Art = nil, nil // ArtID stands for the bytes

	return fmt.Sprint(left) == fmt.Sprint(right)
}

func cfNow() float64 { return float64(time.Now().UnixNano())/float64(time.Second) - cfEpoch }

func (b *mrpBridge) device(ctx context.Context) mediaremote.Device {
	info, err := b.spk.Info(ctx)
	if err != nil {
		return mediaremote.Device{ID: "soundtap", Name: "SoundTap", Model: "SoundTap"}
	}

	return mediaremote.Device{
		ID:   cmpOr(airplayPairingID(info.DeviceID), info.DeviceID),
		Name: info.Name, Model: homeModel, Build: info.Software,
	}
}

// homeModel is the model shairport-sync gives Apple Home (home_model in shairport-sync.conf).
// DEVICE_INFO's modelID matches it, as the Home tile expects.
const homeModel = "AirPlaySpeaker1,1"

// RFC 4122 version and variant bits.
const (
	uuidKeepVersion = 0x0f
	uuidVersion5    = 0x50
	uuidKeepVariant = 0x3f
	uuidVariant     = 0x80
)

// shairportDeviceNamespace is shairport-sync's SHAIRPORT_SYNC_DEVICE_NAMESPACE (definitions.h),
// the UUID 01d7c137-6316-455d-a52f-dfb529f26adf as its 16 bytes.
const shairportDeviceNamespace = "\x01\xd7\xc1\x37\x63\x16\x45\x5d\xa5\x2f\xdf\xb5\x29\xf2\x6a\xdf"

// airplayPairingID is the pairing identifier (pi) shairport-sync derives from the device ID
// that shairportConf pins: a name-based (version 5) UUID of the ID as "aa:bb:cc:dd:ee:ff".
// iOS ties the relay's DEVICE_INFO to the AirPlay speaker by it, so the relay sends the pi
// as uniqueIdentifier, deviceUID and outputDeviceUID. It is "" for an ID that is no MAC.
func airplayPairingID(deviceID string) string {
	number, err := strconv.ParseUint(deviceID, 16, airplayDeviceIDBits)
	if err != nil || len(deviceID) != airplayDeviceIDDigits {
		return ""
	}

	mac := binary.BigEndian.AppendUint64(nil, number)[2:]
	name := fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5])

	sum := sha1.Sum([]byte(shairportDeviceNamespace + name)) //nolint:gosec // RFC 4122 version 5
	sum[6] = sum[6]&uuidKeepVersion | uuidVersion5
	sum[8] = sum[8]&uuidKeepVariant | uuidVariant

	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// state builds what the tile shows; b.mu held.
func (b *mrpBridge) state(ctx context.Context) (mediaremote.State, error) {
	var state mediaremote.State

	snap := b.spk.StatusSnapshot()
	state.Volume = float32(snap.Output()) / percent

	presets, _ := b.spk.Presets(ctx)

	if standingBy(&snap) {
		b.standbyState(ctx, &state, presets)

		return state, nil
	}

	playing, err := b.now(ctx)
	if err != nil {
		return state, fmt.Errorf("now playing: %w", err)
	}

	state.Playing = playing.PlayStatus == playPlaying || playing.PlayStatus == playBuffering
	state.Title, state.Subtitle, state.Album = playing.Track, playing.Artist, playing.Album
	state.CanSkip = playing.CanSkip

	preset := presetOf(presets, playing, b.spk.SelectedSlot())
	if preset.Slot > 0 {
		b.idle.Store(int64(preset.Slot))
	}

	if playing.Source == sourceTuneIn {
		state.Station, state.Subtitle = playing.Station, playing.Station

		if playing.Artist != "" && playing.Track != "" {
			state.Title = playing.Artist + " – " + playing.Track
		}
	}

	// Radio and any preset, a Spotify one too, step through the presets on next and previous.
	if playing.Source == sourceTuneIn || preset.Slot > 0 {
		state.CanSkip = len(playablePresets(presets)) > 1
	}

	if preset.Slot > 0 {
		state.Subtitle = fmt.Sprintf("Preset %d · %s", preset.Slot, cmpOr(state.Subtitle, preset.Name))
	}

	if state.Title == "" {
		state.Title = cmpOr(playing.Station, playing.Source)
	}

	if state.Subtitle == state.Title {
		state.Subtitle = ""
	}

	if source, pos, dur := b.spk.Position(); source == playing.Source && dur > 0 {
		state.Duration, state.Elapsed = msToSeconds(dur), msToSeconds(pos)
		state.CanSeek = b.seek[playing.Source] != nil
	}

	// A station started from the web UI has no cover until the speaker reports one; the
	// preset's logo stands in.
	b.setArt(ctx, &state, cmpOr(playing.Art, preset.Logo))

	return state, nil
}

// standbyState offers the last preset played, paused, so the tile's play button starts it.
func (b *mrpBridge) standbyState(ctx context.Context, state *mediaremote.State, presets []speaker.Preset) {
	slot := b.idleSlot(presets)

	for _, p := range presets {
		if p.Slot == slot {
			state.Title, state.Station = p.Name, p.Name
			state.Subtitle = fmt.Sprintf("Preset %d · %s", slot, p.Name)
			state.CanSkip = len(playablePresets(presets)) > 1
			b.setArt(ctx, state, p.Logo)
		}
	}
}

// idleSlot is the last preset played when it still holds a station, else the first one that
// does; 0 when none does.
func (b *mrpBridge) idleSlot(presets []speaker.Preset) int {
	slots := playablePresets(presets)
	if slot := int(b.idle.Load()); slices.Contains(slots, slot) {
		return slot
	}

	if len(slots) == 0 {
		return 0
	}

	return slots[0]
}

func msToSeconds(ms int) float64 { return float64(ms) / float64(time.Second/time.Millisecond) }

func cmpOr(first, second string) string {
	if first != "" {
		return first
	}

	return second
}

// setArt fills the artwork from url, fetching it once per url; b.mu held.
func (b *mrpBridge) setArt(ctx context.Context, state *mediaremote.State, url string) {
	if url != b.artURL {
		b.artURL, b.artData = url, nil
		if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
			b.artData = b.art(ctx, url)
		}
	}

	if len(b.artData) == 0 {
		return
	}

	sum := fnv.New64a()
	_, _ = sum.Write([]byte(url))
	state.Art, state.ArtMIME = b.artData, http.DetectContentType(b.artData)
	state.ArtID = strconv.FormatUint(sum.Sum64(), 16)

	size, _, err := image.DecodeConfig(bytes.NewReader(b.artData))
	if err == nil {
		state.ArtWidth, state.ArtHeight = size.Width, size.Height
	}
}

// fetchArt downloads a cover or logo, JPEG or PNG and at most mrpArtMax bytes.
func fetchArt(ctx context.Context, client *http.Client, url string) []byte {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, mrpArtMax+1))
	if err != nil || resp.StatusCode != http.StatusOK || len(data) > mrpArtMax {
		return nil
	}

	if kind := http.DetectContentType(data); kind != "image/jpeg" && kind != "image/png" {
		return nil
	}

	return data
}

// presetOf is the preset that holds what plays, Slot 0 when none does.
func presetOf(presets []speaker.Preset, playing *speaker.NowPlaying, selected int) speaker.Preset {
	var match speaker.Preset

	for _, preset := range presets {
		if (playing.Location != "" && preset.Location == playing.Location) ||
			(playing.StationID != "" && preset.StationID == playing.StationID) {
			if preset.Slot == selected {
				return preset
			}

			if match.Slot == 0 {
				match = preset
			}
		}
	}

	return match
}

// playablePresets are the slots that hold a station, in order. A scene is none: skipping from
// station to station must not start one on other speakers.
func playablePresets(presets []speaker.Preset) []int {
	slots := make([]int, 0, len(presets))

	for _, p := range presets {
		if p.Source != speaker.SourceScene && (p.Location != "" || p.StationID != "") {
			slots = append(slots, p.Slot)
		}
	}

	slices.Sort(slots)

	return slots
}

// stepPreset is the slot after (dir 1) or before (dir -1) cur, wrapping round; the first
// one when cur is not a preset.
func stepPreset(slots []int, cur, dir int) int {
	if len(slots) == 0 {
		return 0
	}

	i := slices.Index(slots, cur)
	if i < 0 {
		return slots[0]
	}

	return slots[(i+dir+len(slots))%len(slots)]
}

// airplayMediaRemote takes a /command body from the metadata pipe and, when it carries
// MediaRemote messages, hands them to the bridge. It reports whether it did.
func airplayMediaRemote(ctx context.Context, body string) bool {
	bridge := airplayMRP.Load()
	if bridge == nil {
		return false
	}

	top, ok := parseBplist([]byte(body))
	cmd, _ := top.(map[string]any)
	params, _ := cmd["params"].(map[string]any)

	data, isData := params["data"].([]byte)
	if !ok || !isData {
		return false
	}

	bridge.handle(ctx, bytes.Clone(data))

	return true
}

// handle answers what iOS sent.
func (b *mrpBridge) handle(ctx context.Context, data []byte) {
	ctx = speaker.WithOrigin(ctx, "airplay remote", "") // the Home tile, Control Center

	msgs, err := mediaremote.Decode(data)
	if err != nil {
		b.log.Debug("home tile: bad message", "err", err)
	}

	for _, msg := range msgs {
		b.log.Debug("home tile: from the iPhone", "type", msg.Type, "command", msg.Command.String())

		switch msg.Type {
		case mediaremote.TypeDeviceInfo:
			b.queue(mediaremote.DeviceInfo(msg.ID, b.device(ctx)))
			b.refresh(ctx, true, "")
		case mediaremote.TypeGetState, mediaremote.TypePlaybackQueueReq:
			b.refresh(ctx, true, msg.ID)
		case mediaremote.TypeClientUpdates:
			b.refresh(ctx, true, "")
			b.queue(mediaremote.Ack(msg.ID))
		case mediaremote.TypeSendCommand:
			b.runCommand(ctx, msg)
		case mediaremote.TypeSetVolume:
			b.setVolume(ctx, msg)
		case mediaremote.TypeGetVolumeCapabs:
			b.queue(mediaremote.Ack(msg.ID))
			b.queue(mediaremote.VolumeCapabilitiesChanged(b.device(ctx)))
			b.queue(mediaremote.UpdateOutputDevice(b.device(ctx), float32(b.spk.StatusSnapshot().Output())/percent))
		case mediaremote.TypeGetVolume:
			volume := float32(b.spk.StatusSnapshot().Output()) / percent
			b.queue(mediaremote.VolumeResult(msg.ID, volume))
		case mediaremote.TypeSetConnectionState:
		default:
			b.log.Info("home tile: message not handled", "type", msg.Type)

			if msg.ID != "" {
				b.queue(mediaremote.Ack(msg.ID))
			}
		}
	}
}

// setVolume moves the master volume to the tile's slider, the path the speaker's keys take,
// whatever the source. The slider shows the level heard, so a level above it on a muted speaker
// is the owner turning it up and ends the mute; the same level or a lower one leaves the mute.
func (b *mrpBridge) setVolume(ctx context.Context, msg mediaremote.Message) {
	if math.IsNaN(float64(msg.Volume)) {
		b.queue(mediaremote.Ack(msg.ID))

		return
	}

	level := int(math.Round(float64(min(max(msg.Volume, 0), 1)) * percent))

	err := b.volume.apply(ctx, level, b.spk.SetHeardVolume)
	if err != nil {
		b.log.Info("home tile volume failed", "level", level, "err", err)
	} else {
		b.log.Info("home tile volume", "level", level)
	}

	b.queue(mediaremote.Ack(msg.ID))
	// Held to the maximum volume (ADR 0156): the tile is sent the level heard, or its slider
	// stays where it was dragged.
	b.refresh(ctx, b.spk.StatusSnapshot().Output() != level, "")
}

func (b *mrpBridge) runCommand(ctx context.Context, msg mediaremote.Message) {
	err := b.command(ctx, msg)
	if err != nil {
		b.log.Info("home tile command failed", "command", msg.Command.String(), "err", err)
	} else {
		b.log.Info("home tile command", "command", msg.Command.String())
	}

	b.queue(mediaremote.CommandResult(msg.ID, err == nil))
	b.refresh(ctx, true, "")
}

// command runs a transport command the way the speaker's own keys do. Radio skips through
// the presets.
func (b *mrpBridge) command(ctx context.Context, msg mediaremote.Message) error {
	keys := map[mediaremote.Command]string{
		mediaremote.Play: "PLAY", mediaremote.Pause: "PAUSE", mediaremote.Toggle: "PLAY_PAUSE",
		mediaremote.Stop: "STOP", mediaremote.Next: "NEXT_TRACK", mediaremote.Previous: "PREV_TRACK",
	}

	snap := b.spk.StatusSnapshot()
	if standingBy(&snap) {
		return b.wake(ctx, msg.Command)
	}

	source := snap.Source

	if msg.Command == mediaremote.Next || msg.Command == mediaremote.Previous {
		slot, err := b.stepPresets(ctx, msg.Command)
		if err != nil || slot > 0 || source == sourceTuneIn {
			return err
		}
	}

	if msg.Command == mediaremote.Seek {
		seek := b.seek[source]
		if seek == nil {
			return errNoCommand
		}

		return seek(ctx, time.Duration(msg.Position*float64(time.Second)))
	}

	key, ok := keys[msg.Command]
	if !ok {
		return errNoCommand
	}

	return b.spk.Key(ctx, key) //nolint:wrapcheck // logged as is
}

// wake starts the preset the tile offers in standby on play, or the one after or before it
// on next and previous; other commands have nothing to do.
func (b *mrpBridge) wake(ctx context.Context, cmd mediaremote.Command) error {
	presets, err := b.spk.Presets(ctx)
	if err != nil {
		return fmt.Errorf("presets: %w", err)
	}

	slot := b.idleSlot(presets)

	switch cmd {
	case mediaremote.Play, mediaremote.Toggle:
	case mediaremote.Next:
		slot = stepPreset(playablePresets(presets), slot, 1)
	case mediaremote.Previous:
		slot = stepPreset(playablePresets(presets), slot, -1)
	case mediaremote.Pause, mediaremote.Stop, mediaremote.Seek:
		return nil
	default:
		return errNoCommand
	}

	if slot == 0 {
		return errNoCommand
	}

	b.idle.Store(int64(slot))

	// The preset's key, as on the speaker: in standby half of a stereo pair hands it to its
	// pair's leader (ADR 0107), where waking the speaker first played it alone on its one side.
	return b.spk.Key(ctx, "PRESET_"+strconv.Itoa(slot)) //nolint:wrapcheck // logged as is
}

// stepPresets plays the next or previous preset when radio or a preset plays and reports the
// slot it played; 0 when something else plays, which then skips on its own.
func (b *mrpBridge) stepPresets(ctx context.Context, cmd mediaremote.Command) (int, error) {
	presets, err := b.spk.Presets(ctx)
	if err != nil {
		return 0, fmt.Errorf("presets: %w", err)
	}

	playing, err := b.now(ctx)
	if err != nil {
		return 0, fmt.Errorf("now playing: %w", err)
	}

	cur := presetOf(presets, playing, b.spk.SelectedSlot()).Slot
	if cur == 0 && playing.Source != sourceTuneIn {
		return 0, nil
	}

	dir := 1
	if cmd == mediaremote.Previous {
		dir = -1
	}

	slot := stepPreset(playablePresets(presets), cur, dir)
	if slot == 0 {
		return 0, errNoCommand
	}

	return slot, b.spk.PlayPreset(ctx, slot) //nolint:wrapcheck // logged as is
}

// queue hands a frame to the pipe writer; it drops it when shairport-sync is not reading.
func (b *mrpBridge) queue(payload []byte) {
	frame := make([]byte, 0, mrpFrameHead+len(payload))
	frame = append(frame, mrpMessage)
	frame = binary.BigEndian.AppendUint32(frame, uint32(len(payload))) //nolint:gosec // bounded by the art cap
	frame = append(frame, payload...)

	select {
	case b.out <- frame:
	default:
		b.log.Debug("home tile: frame dropped")
	}
}

// writePipe keeps mrpPipe open for shairport-sync and writes the frames. On each (re)open it
// sends the relay flag first, as a restarted shairport-sync starts without it.
func (b *mrpBridge) writePipe(ctx context.Context) {
	for ctx.Err() == nil {
		pipe, err := openMRPPipe(mrpPipe)
		if err != nil {
			if !sleepCtx(ctx, mrpRetry) {
				return
			}

			continue
		}

		b.drain(ctx, pipe)
		_ = pipe.Close()
	}
}

func (b *mrpBridge) drain(ctx context.Context, pipe *os.File) {
	// The flag is written from b.relay, never queued: it cannot be dropped with a full queue
	// or go out of order, and a reopened pipe gets it first.
	flag := flagByte(b.relay.Load())

	_, err := pipe.Write([]byte{mrpFlag, 0, 0, 0, 1, flag})
	if err != nil {
		return
	}

	b.log.Info("home tile: shairport-sync reads the relay pipe")

	gone, stop := readerGone(pipe)
	defer stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-gone:
			return // reopen, so a restarted shairport-sync gets the flag first
		case <-b.flagChanged:
			if now := flagByte(b.relay.Load()); now != flag {
				flag = now

				_, err := pipe.Write([]byte{mrpFlag, 0, 0, 0, 1, flag})
				if err != nil {
					return
				}
			}
		case frame := <-b.out:
			_, err := pipe.Write(frame)
			if err != nil {
				return // shairport-sync went away; reopen
			}
		}
	}
}

// readerGone returns a channel closed once pipe has no reader left. A restarted
// shairport-sync opens the FIFO whose write end the bridge still holds, so no open of the
// bridge's tells it, and a write may never come in standby: without this the new process
// never got the flag. The wait is one blocking poll, no wake-ups; the returned func ends it.
func readerGone(pipe *os.File) (<-chan struct{}, func()) {
	done := make(chan struct{})

	stopRead, stopWrite, err := os.Pipe()
	if err != nil {
		return done, func() {}
	}

	fds := []unix.PollFd{
		{Fd: int32(pipe.Fd()), Events: 0},               //nolint:gosec // a file descriptor fits
		{Fd: int32(stopRead.Fd()), Events: unix.POLLIN}, //nolint:gosec // a file descriptor fits
	}

	safego.Go("home tile reader watch", func() {
		defer close(done)
		defer stopRead.Close()

		for {
			// A FIFO's write end reports POLLERR while no reader has it open.
			_, err := unix.Poll(fds, -1)
			if !errors.Is(err, unix.EINTR) {
				return
			}
		}
	})

	return done, func() {
		_ = stopWrite.Close() // POLLHUP on stopRead ends the poll

		<-done
	}
}

// openMRPPipe creates the FIFO at path when missing and opens its write end once a reader
// has it.
func openMRPPipe(path string) (*os.File, error) {
	err := syscall.Mkfifo(path, mrpPipeMode)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("mkfifo: %w", err)
	}

	_ = os.Chmod(path, mrpPipeMode) // umask

	// Non-blocking, the open fails at once (ENXIO) while nobody reads; then blocking writes
	// so a frame larger than PIPE_BUF goes out whole.
	pipeFD, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}

	err = syscall.SetNonblock(pipeFD, false)
	if err != nil {
		_ = syscall.Close(pipeFD)

		return nil, fmt.Errorf("blocking: %w", err)
	}

	return os.NewFile(uintptr(pipeFD), path), nil
}
