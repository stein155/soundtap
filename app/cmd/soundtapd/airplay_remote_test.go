// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAirPlayKeyNeedsASender(t *testing.T) {
	t.Parallel()

	remote := new(dacpRemote)

	err := airplayKey(t.Context(), remote, "next")
	if !errors.Is(err, errNoAirPlayRemote) {
		t.Errorf("no sender: %v", err)
	}

	remote.note("daid", "ABC")
	remote.note("acre", "123")

	if id, token := remote.get(); id != "ABC" || token != "123" {
		t.Errorf("kept %q %q", id, token)
	}
}

// The DACP address is whatever an mDNS announcement says, so a key press must not reach
// the speaker's own loopback services. A redirect there is refused by the same client
// (upnp.MediaClient), whose own tests cover it.
func TestAirPlayKeyStaysOffLoopback(t *testing.T) {
	t.Parallel()

	reached := make(chan string, 2)

	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		reached <- r.URL.Path
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	_, port, _ := net.SplitHostPort(addr)

	for _, host := range []string{addr, "localhost:" + port} {
		err := sendDACP(t.Context(), host, "nextitem", "123")
		if err == nil {
			t.Errorf("DACP to %s sent", host)
		}
	}

	select {
	case path := <-reached:
		t.Errorf("loopback service got %s", path)
	default:
	}
}
