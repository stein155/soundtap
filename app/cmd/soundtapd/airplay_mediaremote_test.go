// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/mediaremote"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

type fakeTileSpeaker struct {
	snap    speakerstate.StatusSnapshot
	presets []speaker.Preset
	played  int
	keys    []string
	volume  int
}

func (*fakeTileSpeaker) Info(context.Context) (*speaker.Info, error) {
	return &speaker.Info{DeviceID: "dev", Name: "Kitchen", Type: "SoundTouch 10", Software: "1.0", IP: ""}, nil
}

func (f *fakeTileSpeaker) StatusSnapshot() speakerstate.StatusSnapshot { return f.snap }

func (*fakeTileSpeaker) Changed() <-chan struct{} { return nil }

func (f *fakeTileSpeaker) Presets(context.Context) ([]speaker.Preset, error) { return f.presets, nil }

func (f *fakeTileSpeaker) SelectedSlot() int { return f.played }

func (f *fakeTileSpeaker) PlayPreset(_ context.Context, slot int) error {
	f.played = slot

	return nil
}

// Key records a preset key as the preset played, any other in keys.
func (f *fakeTileSpeaker) Key(_ context.Context, key string) error {
	if slot, ok := strings.CutPrefix(key, "PRESET_"); ok {
		f.played, _ = strconv.Atoi(slot)

		return nil
	}

	f.keys = append(f.keys, key)

	return nil
}

func (f *fakeTileSpeaker) SetHeardVolume(_ context.Context, level int) error {
	f.volume = level

	return nil
}

func (*fakeTileSpeaker) Position() (string, int, int) {
	return sourceSpotify, 30000, 200000
}

func tileSnapshot(source string, standby bool) speakerstate.StatusSnapshot {
	return speakerstate.StatusSnapshot{
		Source: source, PlayStatus: playPlaying, Standby: standby, Volume: 30, Muted: false, Bass: 0,
		Notification: false, EmptyPreset: false, EmptySlot: 0, TransportAck: false, IP: "",
	}
}

func tilePreset(slot int, station string) speaker.Preset {
	return speaker.Preset{Slot: slot, Name: "", StationID: station, Source: "", Type: "", Location: "", Logo: ""}
}

func tileNowPlaying(source, station, track string) *speaker.NowPlaying {
	return &speaker.NowPlaying{
		Source: source, Track: track, Artist: "", Album: "", Station: station, StationID: "", Location: "",
		Art: "", PlayStatus: playPlaying, CanSkip: false, Failed: false, FailReason: "", Unheard: false,
	}
}

func tileBridge(spk *fakeTileSpeaker, playing *speaker.NowPlaying, seeked *time.Duration) *mrpBridge {
	seekSpotify := func(_ context.Context, to time.Duration) error {
		*seeked = to

		return nil
	}

	return newBridge(spk, func(context.Context) (*speaker.NowPlaying, error) { return playing, nil },
		map[string]seekFunc{sourceSpotify: seekSpotify},
		func(context.Context, string) []byte { return nil }, slog.New(slog.DiscardHandler))
}

// tileSent is what the bridge queued for shairport-sync: relay flags, decoded messages and
// their raw bytes.
type tileSent struct {
	flags []byte
	msgs  []mediaremote.Message
	raw   []byte
}

func drainTile(t *testing.T, bridge *mrpBridge) tileSent {
	t.Helper()

	got := tileSent{flags: nil, msgs: nil, raw: nil}

	for {
		select {
		case <-bridge.flagChanged:
			got.flags = append(got.flags, flagByte(bridge.relay.Load()))
		case frame := <-bridge.out:
			size := binary.BigEndian.Uint32(frame[1:mrpFrameHead])
			if int(size) != len(frame)-mrpFrameHead {
				t.Fatalf("frame length %d, payload %d", size, len(frame)-mrpFrameHead)
			}

			payload := frame[mrpFrameHead:]

			msgs, err := mediaremote.Decode(payload)
			if err != nil {
				t.Fatal(err)
			}

			got.msgs, got.raw = append(got.msgs, msgs...), append(got.raw, payload...)
		default:
			return got
		}
	}
}

// mrpRun encodes one message as iOS sends it: type, identifier and an optional body.
func mrpRun(id string, typ, ext int, body []byte) []byte {
	message := []byte{0x08}
	message = binary.AppendUvarint(message, uint64(typ))
	message = append(message, 0x12, byte(len(id)))
	message = append(message, id...)

	if ext != 0 {
		message = binary.AppendUvarint(message, uint64(ext)<<3|2)
		message = binary.AppendUvarint(message, uint64(len(body)))
		message = append(message, body...)
	}

	return append(binary.AppendUvarint(nil, uint64(len(message))), message...)
}

func mrpCommand(cmd mediaremote.Command) []byte { return []byte{0x08, byte(cmd)} }

// Radio shows the preset with its station, and next and previous step through the presets
// that hold a station.
func TestHomeTileRadio(t *testing.T) {
	t.Parallel()

	spk := &fakeTileSpeaker{
		snap:    tileSnapshot(sourceTuneIn, false),
		presets: []speaker.Preset{tilePreset(1, "s1"), tilePreset(2, "s2"), tilePreset(3, ""), tilePreset(4, "s4")},
		played:  0, keys: nil, volume: 0,
	}
	playing := tileNowPlaying(sourceTuneIn, "Test Jazz", "")
	playing.StationID = "s2"
	bridge := tileBridge(spk, playing, nil)
	ctx := context.Background()

	bridge.handle(ctx, mrpRun("ID-1", mediaremote.TypeDeviceInfo, 0, nil))

	got := drainTile(t, bridge)
	if !bytes.Equal(got.flags, []byte{1}) {
		t.Errorf("relay flags %v, want [1]", got.flags)
	}

	if len(got.msgs) == 0 || got.msgs[0].Type != mediaremote.TypeDeviceInfo || got.msgs[0].ID != "ID-1" {
		t.Fatalf("first reply %+v, want DEVICE_INFO ID-1", got.msgs)
	}

	if !bytes.Contains(got.raw, []byte("Preset 2 · Test Jazz")) {
		t.Error("the state does not name the preset")
	}

	for _, step := range []struct {
		from string
		cmd  mediaremote.Command
		want int
	}{
		{"s2", mediaremote.Next, 4},     // 3 is empty
		{"s4", mediaremote.Next, 1},     // wraps round
		{"s1", mediaremote.Previous, 4}, // wraps back
	} {
		playing.StationID = step.from
		bridge.handle(ctx, mrpRun("ID-2", mediaremote.TypeSendCommand, 6, mrpCommand(step.cmd)))

		if spk.played != step.want {
			t.Errorf("%v from %s played preset %d, want %d", step.cmd, step.from, spk.played, step.want)
		}
	}

	if len(spk.keys) != 0 {
		t.Errorf("radio skips pressed keys %v", spk.keys)
	}
}

// Spotify seeks and pauses through the speaker; the volume is set in percent.
func TestHomeTileSpotify(t *testing.T) {
	t.Parallel()

	var seeked time.Duration

	spk := &fakeTileSpeaker{snap: tileSnapshot(sourceSpotify, false), presets: nil, played: 0, keys: nil, volume: 0}
	bridge := tileBridge(spk, tileNowPlaying(sourceSpotify, "", "Song"), &seeked)
	ctx := context.Background()

	seek := []byte{0x08, byte(mediaremote.Seek), 0x12, 0x09, 0x49}
	seek = binary.LittleEndian.AppendUint64(seek, 0x4059200000000000) // 100.5
	bridge.handle(ctx, mrpRun("ID-1", mediaremote.TypeSendCommand, 6, seek))
	bridge.handle(ctx, mrpRun("ID-2", mediaremote.TypeSendCommand, 6, mrpCommand(mediaremote.Pause)))
	bridge.handle(ctx, mrpRun("ID-3", mediaremote.TypeSetVolume, 55, []byte{0x0d, 0, 0, 0x80, 0x3e})) // 0.25

	if seeked != 100500*time.Millisecond {
		t.Errorf("seeked to %v, want 1m40.5s", seeked)
	}

	if len(spk.keys) != 1 || spk.keys[0] != "PAUSE" {
		t.Errorf("keys %v, want [PAUSE]", spk.keys)
	}

	if spk.volume != 25 {
		t.Errorf("volume %d, want 25", spk.volume)
	}

	results := 0

	for _, msg := range drainTile(t, bridge).msgs {
		if msg.Type == mediaremote.TypeSendCommandResult {
			results++
		}
	}

	if results != 2 {
		t.Errorf("%d command results, want 2", results)
	}
}

// The tile is off for AirPlay, which shows its own now playing; in standby it offers a preset.
func TestHomeTileRelaySource(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		source  string
		standby bool
		want    bool
	}{
		{sourceTuneIn, false, true},
		{sourceBluetooth, false, true},
		{sourceAirPlay, false, false},
		{sourceStandby, false, true},
		{sourceTuneIn, true, true},
	} {
		snap := tileSnapshot(row.source, row.standby)
		if got := relaySource(&snap); got != row.want {
			t.Errorf("relaySource(%s, standby %v) = %v, want %v", row.source, row.standby, got, row.want)
		}
	}
}

// A playing position that moves on by itself is the same state; a jump is not.
func TestHomeTileSameState(t *testing.T) {
	t.Parallel()

	prev := mediaremote.State{
		Playing: true, Title: "x", Subtitle: "", Album: "", Station: "", Duration: 0, Elapsed: 10,
		Art: nil, ArtMIME: "", ArtID: "", ArtWidth: 0, ArtHeight: 0, Volume: 0, CanSkip: false, CanSeek: false,
	}
	next := prev
	next.Elapsed = 15

	if !sameState(&prev, &next, 5) {
		t.Error("five seconds on after five seconds is a new state")
	}

	if sameState(&prev, &next, 0) {
		t.Error("a five second jump is the same state")
	}

	next.Elapsed, next.Title = 10, "y"
	if sameState(&prev, &next, 0) {
		t.Error("a new title is the same state")
	}
}

// The relay's DEVICE_INFO carries the pairing identifier shairport-sync derives from the
// device ID: the value below is the pi the SoundTap PoC advertised for that device ID.
func TestAirPlayPairingID(t *testing.T) {
	t.Parallel()

	for deviceID, want := range map[string]string{
		"02AB5C7E4D19": "ce71e55e-e5a5-5dce-b2e0-443acef6a470",
		"02ab5c7e4d19": "ce71e55e-e5a5-5dce-b2e0-443acef6a470",
		"dev":          "",
	} {
		if got := airplayPairingID(deviceID); got != want {
			t.Errorf("airplayPairingID(%q) = %q, want %q", deviceID, got, want)
		}
	}
}

// A PLAYBACK_QUEUE_REQUEST, which iOS sends after next for the new item's cover, is answered
// by a SET_STATE that carries the request's identifier.
func TestHomeTileAnswersQueueRequest(t *testing.T) {
	t.Parallel()

	spk := &fakeTileSpeaker{
		snap:    tileSnapshot(sourceTuneIn, false),
		presets: []speaker.Preset{tilePreset(1, "s1"), tilePreset(2, "s2")},
		played:  0, keys: nil, volume: 0,
	}
	playing := tileNowPlaying(sourceTuneIn, "Test Jazz", "")
	playing.StationID = "s1"
	bridge := tileBridge(spk, playing, nil)

	bridge.handle(context.Background(), mrpRun("REQ-1", mediaremote.TypePlaybackQueueReq, 0, nil))

	got := drainTile(t, bridge)
	if !slices.ContainsFunc(got.msgs, func(m mediaremote.Message) bool {
		return m.Type == mediaremote.TypeSetState && m.ID == "REQ-1"
	}) {
		t.Errorf("replies %+v, want SET_STATE REQ-1", got.msgs)
	}
}

// A Spotify preset shows its slot and steps through the presets like radio does.
func TestHomeTileSpotifyPreset(t *testing.T) {
	t.Parallel()

	spotify := tilePreset(2, "")
	spotify.Location, spotify.Name = "spotify:artist:x", "Brooks"
	spk := &fakeTileSpeaker{
		snap:    tileSnapshot(sourceSpotify, false),
		presets: []speaker.Preset{tilePreset(1, "s1"), spotify},
		played:  0, keys: nil, volume: 0,
	}
	playing := tileNowPlaying(sourceSpotify, "Brooks", "Song")
	playing.Location = spotify.Location
	bridge := tileBridge(spk, playing, new(time.Duration))
	ctx := context.Background()

	bridge.handle(ctx, mrpRun("ID-1", mediaremote.TypeGetState, 0, nil))

	if !bytes.Contains(drainTile(t, bridge).raw, []byte("Preset 2 · Brooks")) {
		t.Error("the state does not name the Spotify preset")
	}

	bridge.handle(ctx, mrpRun("ID-2", mediaremote.TypeSendCommand, 6, mrpCommand(mediaremote.Next)))

	if spk.played != 1 || len(spk.keys) != 0 {
		t.Errorf("next played preset %d and keys %v, want preset 1 and no keys", spk.played, spk.keys)
	}
}

// A station without a cover of its own shows its preset's logo.
func TestHomeTileArtFromPresetLogo(t *testing.T) {
	t.Parallel()

	preset := tilePreset(3, "s3")
	preset.Logo = "http://logo.example/s3.png"
	spk := &fakeTileSpeaker{
		snap: tileSnapshot(sourceTuneIn, false), presets: []speaker.Preset{preset}, played: 0, keys: nil, volume: 0,
	}
	playing := tileNowPlaying(sourceTuneIn, "Qmusic", "")
	playing.StationID = "s3"

	var fetched string

	bridge := newBridge(spk, func(context.Context) (*speaker.NowPlaying, error) { return playing, nil }, nil,
		func(_ context.Context, url string) []byte {
			fetched = url

			return nil
		}, slog.New(slog.DiscardHandler))

	bridge.handle(context.Background(), mrpRun("ID-1", mediaremote.TypeGetState, 0, nil))

	if fetched != preset.Logo {
		t.Errorf("fetched cover %q, want the preset logo", fetched)
	}
}

// In standby the tile offers the last preset played; play starts it and next starts the one
// after it.
func TestHomeTileStandbyStartsPreset(t *testing.T) {
	t.Parallel()

	radio := tilePreset(4, "s4")
	radio.Name = "Radio 538"
	spk := &fakeTileSpeaker{
		snap: tileSnapshot(sourceTuneIn, false), presets: []speaker.Preset{tilePreset(1, "s1"), radio},
		played: 0, keys: nil, volume: 0,
	}
	playing := tileNowPlaying(sourceTuneIn, "Radio 538", "")
	playing.StationID = "s4"
	bridge := tileBridge(spk, playing, nil)
	ctx := context.Background()

	bridge.handle(ctx, mrpRun("ID-1", mediaremote.TypeGetState, 0, nil))
	drainTile(t, bridge)

	spk.snap = tileSnapshot(sourceStandby, true)

	bridge.handle(ctx, mrpRun("ID-2", mediaremote.TypeGetState, 0, nil))

	if !bytes.Contains(drainTile(t, bridge).raw, []byte("Preset 4 · Radio 538")) {
		t.Error("standby does not offer the last preset")
	}

	for _, step := range []struct {
		cmd  mediaremote.Command
		want int
	}{
		{mediaremote.Play, 4},
		{mediaremote.Next, 1},
	} {
		spk.snap = tileSnapshot(sourceStandby, true)

		bridge.handle(ctx, mrpRun("ID-3", mediaremote.TypeSendCommand, 6, mrpCommand(step.cmd)))

		if spk.played != step.want {
			t.Errorf("%v in standby played preset %d, want %d", step.cmd, spk.played, step.want)
		}
	}

	if len(spk.keys) != 0 {
		t.Errorf("standby pressed keys %v", spk.keys)
	}
}

func TestHomeTileKeuken(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	spk := speakerstate.New()
	spk.OnSpotifyPreset(func(string) {})

	for index, preset := range []struct{ source, kind, location, name string }{
		{sourceTuneIn, "station", "s346477", "Radio 538 Netherland"},
		{sourceTuneIn, "station", "s87683", "Qmusic"},
		{sourceTuneIn, "station", "s346477", "Radio 538 Netherland"},
		{sourceTuneIn, "station", "s47309", "NPO SterrenNL"},
		{sourceTuneIn, "station", "s182221", "Radio Starfighter"},
		{sourceSpotify, "uri", "spotify:collection", "Nummers die je leuk vindt"},
	} {
		err := spk.StorePreset(ctx, index+1, preset.source, preset.kind, preset.location, preset.name, "")
		if err != nil {
			t.Fatal(err)
		}
	}

	// Start on the second copy of Radio 538 before Home connects.
	err := spk.PlayPreset(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}

	bridge := newBridge(spk, spk.NowPlaying, nil, nil, slog.New(slog.DiscardHandler))
	bridge.handle(ctx, mrpRun("open", mediaremote.TypeGetState, 0, nil))

	if !bytes.Contains(drainTile(t, bridge).raw, []byte("Preset 3 · Radio 538")) {
		t.Fatal("Home lost the selected copy of Radio 538")
	}

	step := func(cmd mediaremote.Command, slots ...int) {
		t.Helper()

		for _, want := range slots {
			bridge.handle(ctx, mrpRun("skip", mediaremote.TypeSendCommand, 6, mrpCommand(cmd)))
			drainTile(t, bridge)

			if got := spk.SelectedSlot(); got != want {
				t.Fatalf("%v selected slot %d, want %d", cmd, got, want)
			}
		}
	}

	step(mediaremote.Next, 4, 5, 6, 1, 2, 3, 4)
	step(mediaremote.Previous, 3, 2, 1, 6, 5, 4)

	err = spk.RemovePreset(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}

	step(mediaremote.Next, 6, 1, 2, 3, 4)
	step(mediaremote.Previous, 3, 2, 1, 6, 4)
}

func TestHomeTileCoverOnOpenAndReconnect(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	spk := &fakeTileSpeaker{snap: tileSnapshot(sourceTuneIn, false), presets: nil, played: 0, keys: nil, volume: 0}
	playing := tileNowPlaying(sourceTuneIn, "Qmusic", "")
	playing.Art = "https://logo.example/cover.jpg"
	cover := []byte("\xff\xd8\xffcover")
	attempts := 0
	bridge := newBridge(spk, func(context.Context) (*speaker.NowPlaying, error) { return playing, nil }, nil,
		func(context.Context, string) []byte {
			attempts++
			if attempts == 1 {
				return nil // network unavailable at startup
			}

			return cover
		}, slog.New(slog.DiscardHandler))

	bridge.refresh(ctx, false, "")
	drainTile(t, bridge)

	for _, id := range []string{"open", "reconnect"} {
		bridge.handle(ctx, mrpRun(id, mediaremote.TypeDeviceInfo, 0, nil))

		if !bytes.Contains(drainTile(t, bridge).raw, cover) {
			t.Errorf("%s did not send the cover", id)
		}
	}

	if attempts != 2 {
		t.Errorf("got %d downloads, want one failure and one success", attempts)
	}
}

// The slider moves the master volume whatever plays; a level outside 0..1 is clamped, and iOS
// is answered. A capabilities query gets the announcement again.
func TestHomeTileVolumeSlider(t *testing.T) {
	t.Parallel()

	for _, source := range []string{sourceTuneIn, sourceSpotify, sourceAirPlay, "BLUETOOTH", "AUX"} {
		spk := &fakeTileSpeaker{snap: tileSnapshot(source, false), presets: nil, played: 0, keys: nil, volume: 0}
		bridge := tileBridge(spk, tileNowPlaying(source, "", "Song"), new(time.Duration))
		ctx := context.Background()

		bridge.handle(ctx, mrpRun("ID-1", mediaremote.TypeSetVolume, 55, []byte{0x0d, 0, 0, 0x80, 0x3e})) // 0.25

		if spk.volume != 25 {
			t.Errorf("%s: volume %d, want 25", source, spk.volume)
		}

		bridge.handle(ctx, mrpRun("ID-2", mediaremote.TypeSetVolume, 55, []byte{0x0d, 0, 0, 0x80, 0x40})) // 4.0

		if spk.volume != 100 {
			t.Errorf("%s: volume %d, want 100 for an out of range level", source, spk.volume)
		}

		bridge.handle(ctx, mrpRun("ID-3", mediaremote.TypeGetVolumeCapabs, 0, nil))

		types := map[int]int{}
		for _, msg := range drainTile(t, bridge).msgs {
			types[msg.Type]++
		}

		if types[mediaremote.TypeUnknown] < 3 || types[mediaremote.TypeVolumeCapabsChange] == 0 {
			t.Errorf("%s: replies %v lack acks or the capabilities announcement", source, types)
		}
	}
}

// Both AirPlay sliders, the sender's (pvol) and the Home tile's, set the volume through the
// web server's sender volume, which moves a stereo pair's partner along (ADR 0107).
func TestAirplaySlidersGoThroughSenderVolume(t *testing.T) {
	t.Parallel()

	var asked []int

	volume := senderVolume(func(ctx context.Context, level int, set func(context.Context, int) error) error {
		asked = append(asked, level)

		return set(ctx, level)
	})

	spk := &fakeTileSpeaker{snap: tileSnapshot(sourceAirPlay, false), presets: nil, played: 0, keys: nil, volume: 0}
	bridge := tileBridge(spk, tileNowPlaying(sourceAirPlay, "", "Song"), new(time.Duration))
	bridge.volume = volume
	ctx := context.Background()

	bridge.handle(ctx, mrpRun("ID-1", mediaremote.TypeSetVolume, 55, []byte{0x0d, 0, 0, 0x80, 0x3e})) // 0.25

	state := speakerstate.New()

	err := state.SetSource(ctx, sourceAirPlay)
	if err != nil {
		t.Fatal(err)
	}

	if !airplayVolumeItem(ctx, state, volume, "-15.00,0,0,0", slog.New(slog.DiscardHandler)) {
		t.Fatal("pvol refused")
	}

	if !slices.Equal(asked, []int{25, 50}) || spk.volume != 25 || state.StatusSnapshot().Volume != 50 {
		t.Fatalf("sender volume asked %v, tile %d, speaker %d; want [25 50], 25, 50",
			asked, spk.volume, state.StatusSnapshot().Volume)
	}
}

// Skipping from station to station passes over a scene, which would start on other speakers.
func TestPlayablePresetsAreNoScenes(t *testing.T) {
	t.Parallel()

	got := playablePresets([]speaker.Preset{
		{Slot: 1, Source: sourceTuneIn, StationID: "s1"},
		{Slot: 2, Source: speaker.SourceScene, Location: "019b4d2f1c0000a1b2c3"},
		{Slot: 3, Source: sourceTuneIn, StationID: "s3"},
	})
	if !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("got %v", got)
	}
}

// Play on the tile in standby starts the preset as its key does: half of a stereo pair hands
// it to its pair's leader (ADR 0107) and stays in standby until the pair plays, where it woke
// first and played the preset alone on its one side.
func TestHomeTileStandbyPresetGoesToThePairsLeader(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	spk := speakerstate.New()

	err := spk.StorePreset(ctx, 1, sourceTuneIn, "station", "s87683", "Qmusic", "")
	if err != nil {
		t.Fatal(err)
	}

	var forwarded []string

	spk.OnForwardKey(func(key string, standby bool) bool {
		if standby {
			forwarded = append(forwarded, key)
		}

		return standby
	})

	bridge := newBridge(spk, spk.NowPlaying, nil, nil, slog.New(slog.DiscardHandler))
	bridge.handle(ctx, mrpRun("play", mediaremote.TypeSendCommand, 6, mrpCommand(mediaremote.Play)))
	drainTile(t, bridge)

	if !slices.Equal(forwarded, []string{"PRESET_1"}) || !spk.StatusSnapshot().Standby {
		t.Fatalf("forwarded %v, standby %v; want PRESET_1 handed to the leader, this half in standby",
			forwarded, spk.StatusSnapshot().Standby)
	}
}

// A restarted shairport-sync opens the FIFO whose write end the bridge still holds, so the
// bridge sees no new open. drain must return once the old reader left, without writing
// anything, so writePipe reopens and sends the flag first; else the new process advertises
// no relay flag in standby.
func TestHomeTileWriterNoticesReaderLeaving(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "mrp")

	err := syscall.Mkfifo(path, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	readerFD, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}

	_ = syscall.SetNonblock(readerFD, false)
	reader := os.NewFile(uintptr(readerFD), path)

	pipe, err := openMRPPipe(path)
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()

	bridge := newBridge(&fakeTileSpeaker{}, nil, nil, nil, slog.New(slog.DiscardHandler))
	bridge.relay.Store(true)

	done := make(chan struct{})

	go func() {
		bridge.drain(t.Context(), pipe)
		close(done)
	}()

	frame := make([]byte, mrpFrameHead+1)

	_, err = io.ReadFull(reader, frame)
	if err != nil || !bytes.Equal(frame, []byte{mrpFlag, 0, 0, 0, 1, 1}) {
		t.Fatalf("first frame %x, %v; want the flag on", frame, err)
	}

	_ = reader.Close() // shairport-sync stops

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the writer kept a pipe nobody reads; a new shairport-sync would never get the flag")
	}
}
