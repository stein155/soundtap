// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mediaremote_test

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/stein155/soundtap/app/internal/mediaremote"
)

// fromIOS is a run as an iPhone sends it, encoded with pyatv's MediaRemote protobufs:
// DEVICE_INFO (ID-1), SEND_COMMAND seek to 100.5 s (ID-2), SET_VOLUME 0.25 (ID-3) and
// SEND_COMMAND next track (ID-4).
const fromIOS = "44080f120449442d312000aa052437463345443443362d343133302d343831422d414537392d36303238" +
	"3039433246303133a201100a0550484f4e45120550686f6e653801400801120449442d322000aa052434463332" +
	"303034422d313043302d343733422d414338382d463032463145414536464330320d082d12094900000000002059" +
	"40390833120449442d332000aa052434384630413241412d313832332d344439372d423233312d424344384339" +
	"443343343636ba03050d0000803e350801120449442d342000aa052431463732423743422d463043332d343244" +
	"412d383443382d31453433444436333546303332020805"

func TestDecodeFromIOS(t *testing.T) {
	t.Parallel()

	data, err := hex.DecodeString(fromIOS)
	if err != nil {
		t.Fatal(err)
	}

	got, err := mediaremote.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	want := []mediaremote.Message{
		{Type: mediaremote.TypeDeviceInfo, ID: "ID-1", Command: 0, Position: 0, Volume: 0},
		{Type: mediaremote.TypeSendCommand, ID: "ID-2", Command: mediaremote.Seek, Position: 100.5, Volume: 0},
		{Type: mediaremote.TypeSetVolume, ID: "ID-3", Command: 0, Position: 0, Volume: 0.25},
		{Type: mediaremote.TypeSendCommand, ID: "ID-4", Command: mediaremote.Next, Position: 0, Volume: 0},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d: %+v", len(got), len(want), got)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("message %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDecodeTruncated(t *testing.T) {
	t.Parallel()

	data, _ := hex.DecodeString(fromIOS)

	_, err := mediaremote.Decode(data[:len(data)-3])
	if err == nil {
		t.Error("a cut-off run decoded without an error")
	}
}

// Replies decode as messages of the right type carrying the request's identifier.
func TestRepliesRoundTrip(t *testing.T) {
	t.Parallel()

	dev := mediaremote.Device{ID: "dev", Name: "Kitchen", Model: "SoundTouch 10", Build: "1.0"}
	state := mediaremote.State{
		Playing: true, Title: "Morning Show", Subtitle: "Preset 1 · Test FM", Album: "", Station: "Test FM",
		Duration: 0, Elapsed: 0, Art: []byte{0xff, 0xd8}, ArtMIME: "image/jpeg", ArtID: "a",
		ArtWidth: 1, ArtHeight: 1, Volume: 0.3, CanSkip: true, CanSeek: false,
	}

	run := make([]byte, 0, 1024)

	run = append(run, mediaremote.DeviceInfo("ID-1", dev)...)
	run = append(run, mediaremote.States("ID-2", dev, &state, 1)...)
	run = append(run, mediaremote.CommandResult("ID-3", true)...)
	run = append(run, mediaremote.VolumeResult("ID-4", 0.3)...)
	run = append(run, mediaremote.Ack("ID-5")...)

	got, err := mediaremote.Decode(run)
	if err != nil {
		t.Fatal(err)
	}

	types := []int{
		mediaremote.TypeDeviceInfo, mediaremote.TypeSetNowPlayingClnt, mediaremote.TypeSetNowPlayingPlyr,
		mediaremote.TypeSetState, mediaremote.TypeVolumeAvailability, mediaremote.TypeVolumeCapabsChange,
		mediaremote.TypeUpdateOutputDevice, mediaremote.TypeVolumeDidChange,
		mediaremote.TypeSendCommandResult, mediaremote.TypeGetVolumeResult, mediaremote.TypeUnknown,
	}
	ids := []string{"ID-1", "", "", "ID-2", "", "", "", "", "ID-3", "ID-4", "ID-5"}

	if len(got) != len(types) {
		t.Fatalf("got %d messages, want %d", len(got), len(types))
	}

	for i := range types {
		if got[i].Type != types[i] || got[i].ID != ids[i] {
			t.Errorf("message %d: type %d id %q, want type %d id %q", i, got[i].Type, got[i].ID, types[i], ids[i])
		}
	}

	if !bytes.Contains(run, []byte("Preset 1 · Test FM")) {
		t.Error("the state does not carry the subtitle")
	}
}

// The queue item's identifier follows the item: with one fixed identifier the Home tile did
// not follow next and previous to the new station.
func TestItemFollowsStation(t *testing.T) {
	t.Parallel()

	dev := mediaremote.Device{ID: "pi", Name: "SoundTap", Model: "AirPlaySpeaker1,1", Build: "1"}
	itemOf := func(station string, elapsed float64) []byte {
		state := tileState(station)
		state.Elapsed = elapsed
		out := mediaremote.States("", dev, &state, 0)

		at := bytes.Index(out, []byte("soundtap-"))
		if at < 0 {
			t.Fatal("no item identifier")
		}

		return out[at : at+len("soundtap-")+8]
	}

	if !bytes.Equal(itemOf("Radio 1", 1), itemOf("Radio 1", 40)) {
		t.Error("the identifier changed with the position")
	}

	if bytes.Equal(itemOf("Radio 1", 1), itemOf("Radio 2", 1)) {
		t.Error("the identifier stayed the same for another station")
	}
}

// The cover carries the item's identifier as its artworkIdentifier, and every message its own
// uniqueIdentifier, as the Home tile expects them: with a separate art identifier the Home tile
// dropped the cover after next.
func TestArtworkUsesItemIdentifier(t *testing.T) {
	t.Parallel()

	dev := mediaremote.Device{ID: "pi", Name: "SoundTap", Model: "AirPlaySpeaker1,1", Build: "1"}
	state := tileState("Radio 1")
	state.Art, state.ArtMIME, state.ArtID = []byte{0xff, 0xd8}, "image/jpeg", "a1"
	out := mediaremote.States("", dev, &state, 0)

	at := bytes.Index(out, []byte("soundtap-"))
	if at < 0 {
		t.Fatal("no item identifier")
	}

	if id := out[at : at+len("soundtap-")+8]; bytes.Count(out, id) != 2 {
		t.Errorf("item identifier %s appears %d times, want item and artwork", id, bytes.Count(out, id))
	}

	if bytes.Equal(mediaremote.Ack("x"), mediaremote.Ack("x")) {
		t.Error("two messages share a uniqueIdentifier")
	}
}

// tileState is a playing radio station without art.
func tileState(station string) mediaremote.State {
	return mediaremote.State{
		Playing: true, Title: station, Subtitle: "", Album: "", Station: station, Duration: 0, Elapsed: 0,
		Art: nil, ArtMIME: "", ArtID: "", ArtWidth: 0, ArtHeight: 0, Volume: 0, CanSkip: true, CanSeek: false,
	}
}

// The state push announces absolute volume control, in the context-wide availability and for the
// speaker's own output device: available (field 1 = 1) and Absolute (field 2 = 2).
func TestStatesAnnounceAbsoluteVolume(t *testing.T) {
	t.Parallel()

	dev := mediaremote.Device{ID: "dev-uid", Name: "Kitchen", Model: "m", Build: "1"}
	state := mediaremote.State{
		Playing: false, Title: "", Subtitle: "", Album: "", Station: "", Duration: 0, Elapsed: 0, Art: nil,
		ArtMIME: "", ArtID: "", ArtWidth: 0, ArtHeight: 0, Volume: 0.4, CanSkip: false, CanSeek: false,
	}
	run := mediaremote.States("", dev, &state, 1)

	if !bytes.Contains(run, []byte{0x08, 0x01, 0x10, 0x02}) {
		t.Error("no available+absolute volume capabilities in the state push")
	}

	changed := mediaremote.VolumeCapabilitiesChanged(dev)
	if !bytes.Contains(changed, []byte("dev-uid")) || !bytes.Contains(changed, []byte{0x08, 0x01, 0x10, 0x02}) {
		t.Errorf("capabilities change lacks the output device: %x", changed)
	}

	update := mediaremote.UpdateOutputDevice(dev, 0.4)
	if !bytes.Contains(update, []byte("dev-uid")) || !bytes.Contains(update, []byte{0xc8, 0x01, 0x01}) ||
		!bytes.Contains(update, []byte{0xa8, 0x02, 0x02}) {
		t.Errorf("output device update lacks the id, volume control flag or absolute capabilities: %x", update)
	}

	if !bytes.Contains(run, []byte{0xc8, 0x01, 0x01, 0xa8, 0x02, 0x02}) {
		t.Error("the state push carries no output device descriptor with volume control")
	}

	got, err := mediaremote.Decode(changed)
	if err != nil || len(got) != 1 || got[0].Type != mediaremote.TypeVolumeCapabsChange {
		t.Errorf("capabilities change decodes as %+v, %v", got, err)
	}
}
