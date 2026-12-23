// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A stream URL of the user's own that fails shows the same reasons a TuneIn station does,
// not "decoder stopped": what the read-ahead met opening it is what ffmpeg then fails on.
func TestRunPlayerShowsWhyACustomStreamFailed(t *testing.T) {
	t.Parallel()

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
		cfg := testConfig()
		cfg.readAhead = &http.Client{Transport: roundTripFunc(scenario.answer)}

		fakeDecoder(t, cfg, "exit 1")
		speakerState := startPlayerWith(t, nil, cfg)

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

	_, err := ownStreamURLs(t.Context(), playlistClient, "http://127.0.0.1/api/reboot")
	if got := failReason(err); got != reasonUnknown {
		t.Errorf("loopback: failReason = %q, want %q", got, reasonUnknown)
	}

	_, err = ownStreamURLs(t.Context(), playlistClient, "http://no-such-host-alpha33.invalid/live.mp3")
	if got := failReason(err); got != reasonDNS {
		t.Errorf("unresolvable host: failReason = %q (%v), want %q", got, err, reasonDNS)
	}
}

// lanAddr is an address of this machine that is neither loopback nor link-local.
func lanAddr(t *testing.T) string {
	t.Helper()

	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP.To4() != nil && !ipNet.IP.IsLoopback() &&
			!ipNet.IP.IsLinkLocalUnicast() {
			return ipNet.IP.String()
		}
	}

	t.Skip("no LAN address on this machine")

	return ""
}

// The same on the home network, with the production read-ahead client: a stream URL of the
// owner's own that is refused, answers with a certificate nobody trusts, or sends nothing.
func TestRunPlayerShowsWhyACustomLANStreamFailed(t *testing.T) {
	t.Parallel()

	lan := lanAddr(t)
	listen := func() net.Listener {
		l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", lan+":0")
		if err != nil {
			t.Fatal(err)
		}

		return l
	}

	closed := listen()
	closedURL := "http://" + closed.Addr().String() + "/live.mp3"

	_ = closed.Close()

	secure := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	secure.Listener = listen()
	secure.StartTLS()

	t.Cleanup(secure.Close)

	silent := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	silent.Listener = listen()
	silent.Start()

	t.Cleanup(silent.Close)

	cases := map[string]struct{ url, want string }{
		"connection refused": {closedURL, reasonConnect},
		"self-signed TLS":    {secure.URL + "/live.mp3", reasonTLS},
		"200 without audio":  {silent.URL + "/live.mp3", reasonNoAudio},
	}

	for name, scenario := range cases {
		cfg := testConfig()
		fakeDecoder(t, cfg, "exit 1")
		speakerState := startPlayerWith(t, nil, cfg)

		err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", scenario.url, "Own", "", "")
		if err != nil {
			t.Fatal(err)
		}

		deadline := time.Now().Add(8 * time.Second)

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

// A stream URL of the user's own whose server refuses it, or answers 404, fails for good:
// /api/now shows it failed, and the player does not try it again behind that.
func TestRefusedCustomStreamIsNotRetried(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		answer func(*http.Request) (*http.Response, error)
		want   string
	}{
		"connection refused": {
			func(*http.Request) (*http.Response, error) {
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
			}, reasonConnect,
		},
		"404": {
			func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusNotFound, Header: http.Header{},
					Body: io.NopCloser(strings.NewReader("")), ContentLength: 0, Request: r,
				}, nil
			}, reasonNoStream,
		},
	}

	for name, scenario := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig()
			cfg.readAhead = &http.Client{Transport: roundTripFunc(scenario.answer)}
			spawns := fakeDecoder(t, cfg, "exit 1")
			speakerState := startPlayerWith(t, nil, cfg)

			err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl",
				"http://192.0.2.10:9/live.mp3", "Own", "", "")
			if err != nil {
				t.Fatal(err)
			}

			nextSpawn(t, spawns, 2*time.Second)
			noSpawn(t, spawns, retryBackoffMin+2*time.Second)

			now, _ := speakerState.NowPlaying(t.Context())
			if !now.Failed || now.FailReason != scenario.want {
				t.Fatalf("failed %v, reason %q, want %q", now.Failed, now.FailReason, scenario.want)
			}
		})
	}
}

// "Too many requests" asks the speaker to come back later: it is retried.
func TestBusyCustomStreamIsRetried(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusTooManyRequests, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader("")), ContentLength: 0, Request: r,
		}, nil
	})}
	spawns := fakeDecoder(t, cfg, "exit 1")
	speakerState := startPlayerWith(t, nil, cfg)

	err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live.mp3", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	nextSpawn(t, spawns, retryBackoffMin+2*time.Second)
}
