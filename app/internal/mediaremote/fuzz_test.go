// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mediaremote_test

import (
	"encoding/hex"
	"testing"

	"github.com/stein155/soundtap/app/internal/mediaremote"
)

// FuzzDecode feeds Decode what an AirPlay sender may relay as the Home tile's MediaRemote
// messages: it must never panic, and what it returns must stop at the first bad message.
// `go test` runs the seeds; `go test -fuzz=FuzzDecode ./internal/mediaremote` searches further.
func FuzzDecode(f *testing.F) {
	ios, err := hex.DecodeString(fromIOS)
	if err != nil {
		f.Fatal(err)
	}

	f.Add(ios)
	f.Add(mediaremote.Ack("ID-1"))
	f.Add(mediaremote.CommandResult("ID-2", true))
	f.Add(mediaremote.VolumeResult("ID-3", 0.5))
	f.Add([]byte{0x05, 0x08, 0x01, 0x12, 0x01})                               // truncated identifier
	f.Add([]byte{0x7f})                                                       // length past the end
	f.Add([]byte{0x03, 0x0f, 0x00, 0x00})                                     // wire type 7
	f.Add([]byte{0x0a, 0x08, 0x33, 0xba, 0x03, 0x05, 0x0d, 0, 0, 0xc0, 0x7f}) // SET_VOLUME NaN

	f.Fuzz(func(t *testing.T, data []byte) {
		msgs, err := mediaremote.Decode(data)
		if err == nil && len(data) > 0 && len(msgs) == 0 {
			t.Fatalf("%x decoded to nothing without an error", data)
		}

		if len(msgs) > len(data) {
			t.Fatalf("%d messages out of %d bytes", len(msgs), len(data))
		}
	})
}

// FuzzReplyRoundTrip holds the replies the speaker writes to what Decode reads: whatever
// identifier iOS sent comes back intact.
func FuzzReplyRoundTrip(f *testing.F) {
	f.Add("ID-1")
	f.Add("")
	f.Add("\x00\xffé")

	f.Fuzz(func(t *testing.T, messageID string) {
		for name, reply := range map[string][]byte{
			"ack":    mediaremote.Ack(messageID),
			"result": mediaremote.CommandResult(messageID, true),
			"volume": mediaremote.VolumeResult(messageID, 0.25),
		} {
			msgs, err := mediaremote.Decode(reply)
			if err != nil || len(msgs) != 1 || msgs[0].ID != messageID {
				t.Fatalf("%s for %q decoded to %+v, %v", name, messageID, msgs, err)
			}
		}
	})
}
