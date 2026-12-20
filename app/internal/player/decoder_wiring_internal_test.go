// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
)

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestCustomDecoderDiagnosticsReachPlayback(t *testing.T) {
	scenarios := []struct {
		name        string
		status      int
		contentType string
		body        string
		diagnostic  string
		want        string
	}{
		{"http 404", 404, "text/plain", "missing", "", reasonNoStream},
		{"html error", 200, "text/html", "error page", "Invalid data found when processing input", reasonNoAudio},
		{"TLS alert", 200, "audio/mpeg", "bytes", "SSL routines::tlsv1 alert protocol version", reasonTLS},
		{"TLS wrong version", 200, "audio/mpeg", "bytes", "SSL routines::wrong version number", reasonTLS},
		{"TLS no cipher", 200, "audio/mpeg", "bytes", "SSL routines::no shared cipher", reasonTLS},
		{"DNS", 200, "audio/mpeg", "bytes", "Temporary failure in name resolution", reasonDNS},
		{"refused", 200, "audio/mpeg", "bytes", "Connection refused", reasonConnect},
		{"timeout", 200, "audio/mpeg", "bytes", "Connection timed out", reasonConnect},
		{"decoder HTTP", 200, "audio/mpeg", "bytes", "HTTP error 503", reasonNoStream},
		{"EOF", 200, "audio/mpeg", "bytes", "End of file", reasonNoAudio},
		{"unknown", 200, "audio/mpeg", "bytes", "unknown problem", reasonDecoderExit},
		{"TLS transport log", 200, "audio/mpeg", "bytes", "TLS connection established", reasonDecoderExit},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			old := readAheadClient
			readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.HasPrefix(scenario.name, "TLS ") && scenario.name != "TLS transport log" {
					return nil, io.ErrUnexpectedEOF
				}

				return &http.Response{
					StatusCode: scenario.status, Header: http.Header{"Content-Type": {scenario.contentType}},
					Body:          io.NopCloser(strings.NewReader(scenario.body)),
					ContentLength: int64(len(scenario.body)), Request: r,
				}, nil
			})}

			t.Cleanup(func() { readAheadClient = old })
			fakeDecoder(t, fmt.Sprintf("echo '%s' >&2; exit 1", scenario.diagnostic))

			spk := startPlayer(t, nil)

			err := spk.Select(t.Context(), sourceTuneIn, "stationurl",
				"http://192.0.2.10/live", "Own", "", "")
			if err != nil {
				t.Fatal(err)
			}

			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				now, _ := spk.NowPlaying(t.Context())
				if now.Failed {
					if now.FailReason != scenario.want {
						t.Fatalf("got %q, want %q", now.FailReason, scenario.want)
					}

					return
				}

				time.Sleep(10 * time.Millisecond)
			}

			t.Fatal("never failed")
		})
	}
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestCustomCleanExitWithAndWithoutAudio(t *testing.T) {
	for _, hasAudio := range []bool{false, true} {
		t.Run(strconv.FormatBool(hasAudio), func(t *testing.T) {
			old := readAheadClient
			readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
					Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
				}, nil
			})}

			t.Cleanup(func() { readAheadClient = old })
			spawns := fakeDecoder(t, "sleep 0.15; exit 0")

			var written atomic.Uint64

			cfg := testConfig(nil)
			marked := make(chan struct{}, 1)
			drained := make(chan struct{})
			cfg.MarkStreamEnd = func() <-chan struct{} {
				marked <- struct{}{}

				return drained
			}
			cfg.Health = func() audio.Health {
				return audio.Health{
					BusBytes: written.Load(), SourceBytes: written.Load(), SourceNonzeroBlocks: 0, MixedBytes: 0,
					MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
				}
			}

			spk := startPlayerWith(t, nil, cfg)

			err := spk.Select(t.Context(), sourceTuneIn, "stationurl",
				"http://192.0.2.10/live", "Own", "", "")
			if err != nil {
				t.Fatal(err)
			}

			nextSpawn(t, spawns, 2*time.Second)

			select {
			case <-marked:
			case <-time.After(2 * time.Second):
				t.Fatal("clean stream never requested a mixer marker")
			}

			if hasAudio {
				written.Store(4096)
			}

			close(drained)
			time.Sleep(500 * time.Millisecond)

			now, _ := spk.NowPlaying(t.Context())
			if hasAudio && (now.Failed || now.PlayStatus != playStopped) {
				t.Fatalf("clean audio: status %s, failed %v, reason %q", now.PlayStatus, now.Failed, now.FailReason)
			}

			if !hasAudio && (!now.Failed || now.FailReason != reasonNoAudio) {
				t.Fatalf("silent clean exit: failed %v, reason %q", now.Failed, now.FailReason)
			}
		})
	}
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestOldDecoderDiagnosticsDoNotFailNewSelection(t *testing.T) {
	old := readAheadClient
	readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	t.Cleanup(func() { readAheadClient = old })
	once := filepath.Join(t.TempDir(), "once")
	spawns := fakeDecoder(t, "if [ ! -e '"+once+"' ]; then touch '"+once+"'; "+
		"echo 'TLS handshake failed' >&2; sleep 1 >&2 & echo $$ > \"$PIDFILE\"; wait; "+
		"else echo $$ > \"$PIDFILE\"; exec sleep 3; fi")

	spk := startPlayer(t, nil)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl",
		"http://192.0.2.10/first", "First", "", "")
	if err != nil {
		t.Fatal(err)
	}

	first := nextSpawn(t, spawns, 2*time.Second)
	running(t, first.pid)

	err = spk.Select(t.Context(), sourceTuneIn, "stationurl",
		"http://192.0.2.10/second", "Second", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	time.Sleep(1300 * time.Millisecond)

	now, _ := spk.NowPlaying(t.Context())
	if now.Failed {
		t.Fatalf("old decoder failed new selection: %q", now.FailReason)
	}
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestEmptyCustomStreamWithoutMixerHealth(t *testing.T) {
	old := readAheadClient
	readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("")), ContentLength: 0, Request: r,
		}, nil
	})}

	t.Cleanup(func() { readAheadClient = old })
	fakeDecoder(t, "exit 0")
	spk := startPlayer(t, nil)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		now, _ := spk.NowPlaying(t.Context())
		if now.Failed {
			if now.FailReason != reasonNoAudio {
				t.Fatalf("got %q", now.FailReason)
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("empty stream did not fail")
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestShortAudioAfterFailedRetryClearsFailure(t *testing.T) {
	old := readAheadClient
	readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	t.Cleanup(func() { readAheadClient = old })
	once := filepath.Join(t.TempDir(), "once")
	spawns := fakeDecoder(t, "if [ ! -e '"+once+"' ]; then touch '"+once+"'; exit 1; fi; sleep 0.15; exit 0")

	var written atomic.Uint64

	cfg := testConfig(nil)
	marked := make(chan struct{}, 1)
	drained := make(chan struct{})
	cfg.MarkStreamEnd = func() <-chan struct{} {
		marked <- struct{}{}

		return drained
	}
	cfg.Health = func() audio.Health {
		return audio.Health{
			BusBytes: written.Load(), SourceBytes: written.Load(), SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		now, _ := spk.NowPlaying(t.Context())
		if now.Failed {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	now, _ := spk.NowPlaying(t.Context())
	if !now.Failed {
		t.Fatal("first attempt did not fail")
	}

	nextSpawn(t, spawns, retryBackoffMin+3*time.Second)
	written.Store(4096)

	select {
	case <-marked:
	case <-time.After(2 * time.Second):
		t.Fatal("no mixer marker")
	}

	close(drained)

	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		now, _ = spk.NowPlaying(t.Context())
		if !now.Failed && now.PlayStatus == playStopped {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("successful retry still failed: status %s, reason %q", now.PlayStatus, now.FailReason)
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestCustomCleanDropAfterPlayingReconnects(t *testing.T) {
	old := readAheadClient
	readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	t.Cleanup(func() { readAheadClient = old })
	spawns := fakeDecoder(t, "sleep 2; exit 0")

	var written atomic.Uint64

	cfg := testConfig(nil)
	cfg.Health = func() audio.Health {
		n := written.Add(65536)

		return audio.Health{
			BusBytes: n, SourceBytes: n, SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, spk, playPlaying)
	nextSpawn(t, spawns, retryBackoffMin+5*time.Second)
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestCustomDryStreamCleanExitReconnects(t *testing.T) {
	old := readAheadClient

	var requests atomic.Uint64

	readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if requests.Add(1) > 1 {
			return &http.Response{
				StatusCode: http.StatusNotFound, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader("")), ContentLength: 0, Request: r,
			}, nil
		}

		reader, writer := io.Pipe()

		t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })

		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: reader, ContentLength: -1, Request: r,
		}, nil
	})}

	t.Cleanup(func() { readAheadClient = old })
	spawns := fakeDecoder(t, "cat >/dev/null; exit 0")

	var written atomic.Uint64

	cfg := testConfig(nil)
	cfg.Health = func() audio.Health {
		n := written.Add(65536)

		return audio.Health{
			BusBytes: n, SourceBytes: n, SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, spk, playPlaying)

	deadline := time.Now().Add(14 * time.Second)
	for spk.StatusSnapshot().PlayStatus != playBuffering && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	if spk.StatusSnapshot().PlayStatus != playBuffering {
		t.Fatal("read-ahead did not report buffering after running dry")
	}

	nextSpawn(t, spawns, 15*time.Second)
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestCustomRetryCleanExitBeforeConfirmReconnects(t *testing.T) {
	old := readAheadClient
	readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	t.Cleanup(func() { readAheadClient = old })
	// The first attempt plays and drops; the retry moves audio but exits before
	// confirmPlayback's first poll.
	spawns := fakeDecoder(t, `case "$PIDFILE" in */1) sleep 2 ;; esac; exit 0`)

	var written atomic.Uint64

	cfg := testConfig(nil)
	cfg.Health = func() audio.Health {
		n := written.Add(65536)

		return audio.Health{
			BusBytes: n, SourceBytes: n, SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, spk, playPlaying)
	nextSpawn(t, spawns, retryBackoffMin+5*time.Second)
	nextSpawn(t, spawns, retryBackoffMax+5*time.Second)
}

//nolint:paralleltest // swaps the decoder and read-ahead clients
func TestConnectedStreamUnknownExitMeansNoAudio(t *testing.T) {
	old := readAheadClient
	readAheadClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		reader, writer := io.Pipe()

		t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })

		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: reader, ContentLength: -1, Request: r,
		}, nil
	})}

	t.Cleanup(func() { readAheadClient = old })
	fakeDecoder(t, "echo 'unknown problem' >&2; exit 1")

	spk := startPlayer(t, nil)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if now, _ := spk.NowPlaying(t.Context()); now.Failed {
			if now.FailReason != reasonNoAudio {
				t.Fatalf("got %q, want %q", now.FailReason, reasonNoAudio)
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("never failed")
}
