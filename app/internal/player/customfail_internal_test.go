// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A stream URL of the user's own that fails shows the same reasons a TuneIn station does,
// not "decoder stopped": what the read-ahead met opening it is what ffmpeg then fails on.
//
//nolint:paralleltest // swaps readAheadClient, and fakeDecoder's package variables
func TestRunPlayerShowsWhyACustomStreamFailed(t *testing.T) {
	const station = "http://192.0.2.10:8000/live.mp3"

	cases := map[string]struct {
		answer func(*http.Request) (*http.Response, error)
		want   string
	}{
		"connection refused": {
			func(*http.Request) (*http.Response, error) {
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
			}, reasonConnect,
		},
		"self-signed TLS": {
			func(*http.Request) (*http.Response, error) { return nil, x509.UnknownAuthorityError{} }, reasonTLS,
		},
		"host not found": {
			func(*http.Request) (*http.Response, error) {
				return nil, &net.DNSError{Err: "no such host", Name: "radio.example", IsNotFound: true}
			}, reasonDNS,
		},
		"200 without audio": {
			func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("")), ContentLength: 0,
					Header: http.Header{"Content-Type": {"text/html"}}, Request: r,
				}, nil
			}, reasonNoAudio,
		},
	}

	for name, scenario := range cases {
		old := readAheadClient
		readAheadClient = &http.Client{Transport: roundTripFunc(scenario.answer)}

		t.Cleanup(func() { readAheadClient = old })
		fakeDecoder(t, "exit 1")
		speakerState := startPlayer(t, nil)

		err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", station, "Own", "", "")
		if err != nil {
			t.Fatal(err)
		}

		deadline := time.Now().Add(5 * time.Second)

		for {
			now, _ := speakerState.NowPlaying(t.Context())
			if now.Failed {
				if now.FailReason != scenario.want {
					t.Errorf("%s: failReason = %q, want %q", name, now.FailReason, scenario.want)
				}

				break
			}

			if time.Now().After(deadline) {
				t.Errorf("%s: never failed: %s", name, now.PlayStatus)

				break
			}

			time.Sleep(10 * time.Millisecond)
		}
	}
}

// The reasons a failed stream URL of the user's own gets at resolve time.
func TestOwnStreamResolveReasons(t *testing.T) {
	t.Parallel()

	_, err := ownStreamURLs(t.Context(), "http://127.0.0.1/api/reboot")
	if got := failReason(err); got != reasonUnknown {
		t.Errorf("loopback: failReason = %q, want %q", got, reasonUnknown)
	}

	_, err = ownStreamURLs(t.Context(), "http://no-such-host-alpha33.invalid/live.mp3")
	if got := failReason(err); got != reasonDNS {
		t.Errorf("unresolvable host: failReason = %q (%v), want %q", got, err, reasonDNS)
	}
}
