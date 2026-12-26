// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package cast

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// FuzzReadFrame is what a Cast device, or anything at its announced address, sends back.
// readFrame reads one frame or refuses it without reading more than the frame's length says,
// and a frame encodeFrame wrote reads back the same.
func FuzzReadFrame(f *testing.F) {
	f.Add(encodeFrame(frame{
		source: "receiver-0", destination: "sender-0", namespace: nsHeartbeat, payload: `{"type":"PONG"}`,
	}))
	f.Add(encodeFrame(frame{
		source: "receiver-0", destination: "*", namespace: nsReceiver, payload: `{"type":"RECEIVER_STATUS"}`,
	}))
	f.Add([]byte{0, 0, 0, 2, 0x08, 0x00})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0, 0, 0, 3, 0x3a, 0x80, 0x01})

	f.Fuzz(func(t *testing.T, data []byte) {
		from := bytes.NewReader(data)

		got, err := readFrame(from)
		if err != nil {
			return
		}

		if len(data) < lengthBytes || int(binary.BigEndian.Uint32(data)) != len(data)-lengthBytes-from.Len() {
			t.Fatalf("read %d bytes for a frame that says %d", len(data)-from.Len(), binary.BigEndian.Uint32(data))
		}

		again := encodeFrame(got)
		if len(again)-lengthBytes > maxMessage {
			return // fields the frame left out take a few bytes when written
		}

		back, err := readFrame(bytes.NewReader(again))
		if err != nil || back != got {
			t.Fatalf("frame did not come back: %v\n%#v\n%#v", err, got, back)
		}
	})
}
