// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// An answer that comes after its request was given up on is not the next request's, and it
// must not cost the next request its own answer either: a receiver that answered a volume
// change late had the next keep-alive time out, and the session end.
func TestALateAnswerDoesNotHideTheNextOne(t *testing.T) {
	t.Parallel()

	near, far := net.Pipe()

	t.Cleanup(func() { _ = near.Close(); _ = far.Close() })

	ctl := newRTSP(near, "")

	go func() { _, _ = io.Copy(io.Discard, far) }() // the requests

	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	_, err := ctl.call(short, "SET_PARAMETER", "rtsp://x/1", "", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first request: %v, want it given up on", err)
	}

	// The late answer to the first request, and the next request's answer right behind it,
	// before the next request waits: as when its answer is read before its caller looks.
	_, err = far.Write([]byte("RTSP/1.0 200 OK\r\nCSeq: 1\r\n\r\nRTSP/1.0 200 OK\r\nCSeq: 2\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond) // both answers read

	ctx, cancel2 := context.WithTimeout(t.Context(), time.Second)
	defer cancel2()

	_, err = ctl.call(ctx, "OPTIONS", "*", "", nil)
	if err != nil {
		t.Fatalf("the next request lost its answer: %v", err)
	}
}

// Whatever a receiver answers, reading it neither panics nor holds more than maxAnswer.
func FuzzReadAnswer(f *testing.F) {
	f.Add([]byte("RTSP/1.0 200 OK\r\nCSeq: 1\r\nTransport: RTP/AVP/UDP;server_port=6000;control_port=6001\r\n" +
		"Content-Length: 3\r\n\r\nabc"))
	f.Add([]byte("RTSP/1.0 453 Not Enough Bandwidth\r\n\r\n"))
	f.Add([]byte("RTSP/1.0 200 OK\r\nContent-Length: 99999999\r\n\r\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		reader := bufio.NewReader(bytes.NewReader(data))

		for range 4 {
			got, err := readAnswer(reader)
			if err != nil {
				return
			}

			if len(got.body) > maxAnswer {
				t.Fatalf("a body of %d bytes", len(got.body))
			}

			_ = check("OPTIONS", got.status)
			_, _ = port(got.header.Get("Transport"), "server_port")
		}
	})
}
