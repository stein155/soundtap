// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/tunein"
)

// countingResolver fails every lookup with err and counts them; the player asks from its own goroutine.
type countingResolver struct {
	err   error
	calls atomic.Int32
}

func (r *countingResolver) StreamURLs(context.Context, string) ([]string, error) {
	r.calls.Add(1)

	return nil, r.err
}

// A station that cannot be resolved shows as failed, with the reason, and stays failed while
// the player retries in the background: it used to flip back to buffering on every retry, so
// the owner saw nothing but an endless spinner.
func TestRunPlayerKeepsAFailingStationFailedWithItsReason(t *testing.T) {
	t.Parallel()

	resolver := &countingResolver{
		err:   &net.DNSError{Err: "server misbehaving", Name: "opml.radiotime.com"},
		calls: atomic.Int32{},
	}
	speakerState := startPlayer(t, resolver)

	const loc = "/v1/playback/station/s12345"

	err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", loc, "Radio", "", "")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)

	for {
		now, _ := speakerState.NowPlaying(t.Context())
		if now.Failed {
			if now.FailReason != reasonDNS {
				t.Fatalf("failReason = %q, want %q", now.FailReason, reasonDNS)
			}

			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("never failed: %s", now.PlayStatus)
		}

		time.Sleep(10 * time.Millisecond)
	}

	// Past the first retry (after retryBackoffMin) and into the second attempt's resolve.
	end := time.Now().Add(retryBackoffMin + time.Second)
	for ; time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		now, _ := speakerState.NowPlaying(t.Context())
		if !now.Failed || now.PlayStatus != playStopped {
			t.Fatalf("during the retries: failed=%v status=%s, want a failed STOP_STATE", now.Failed, now.PlayStatus)
		}
	}

	if got := resolver.calls.Load(); got < 2 {
		t.Fatalf("resolved %d times, want a retry in the background", got)
	}
}

func TestFailReason(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		err  error
		want string
	}{
		"dns":        {&net.DNSError{Err: "no such host", Name: "x", IsNotFound: true}, reasonDNS},
		"connect":    {&net.OpError{Op: "dial", Err: context.DeadlineExceeded}, reasonConnect},
		"deadline":   {context.DeadlineExceeded, reasonConnect},
		"no stream":  {tunein.ErrNoStreams, reasonNoStream},
		"no url":     {tunein.ErrNoPlayable, reasonNoStream},
		"refused":    {&net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}, reasonConnect},
		"tls":        {x509.UnknownAuthorityError{}, reasonTLS},
		"empty list": {fmt.Errorf("%w http://x/l.pls", errNoMediaIn), reasonNoStream},
		"other":      {context.Canceled, reasonUnknown},
	}
	for name, tc := range cases {
		if got := failReason(tc.err); got != tc.want {
			t.Errorf("%s: failReason = %q, want %q", name, got, tc.want)
		}
	}
}
