// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// A speaker that went back to Bose still answers on port 80, so an open port must not keep
// it listed as a SoundTap speaker: only SoundTap's own /api/info, as that speaker, does.
func TestPeerGoneAsksSoundTapNotThePort(t *testing.T) {
	t.Parallel()

	device := func(srv *httptest.Server) *Device {
		host, port, err := net.SplitHostPort(srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}

		number, err := strconv.Atoi(port)
		if err != nil {
			t.Fatal(err)
		}

		return &Device{
			ID: "SN1", Name: "Zolder", Model: "SoundTouch Wireless Link Adapter", Firmware: "",
			IP: host, Port: uint16(number), Departure: false, Capabilities: nil,
		}
	}

	serve := func(body string, code int) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			status := http.StatusOK
			if r.URL.Path == "/api/info" {
				status = code
			}

			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)

		return srv
	}

	soundtap := serve(`{"id":"SN1","deviceId":"020000000001","name":"Zolder"}`, http.StatusOK)
	if gone, mac := peerGone(t.Context(), device(soundtap)); gone || mac != "020000000001" {
		t.Fatalf("SoundTap answering as the speaker: gone %v, MAC %q", gone, mac)
	}

	bose := serve(`<html>Bose</html>`, http.StatusNotFound)
	if gone, _ := peerGone(t.Context(), device(bose)); !gone {
		t.Fatal("Bose's software on port 80 kept the speaker listed as SoundTap")
	}

	other := serve(`{"id":"SN2"}`, http.StatusOK)
	if gone, _ := peerGone(t.Context(), device(other)); !gone {
		t.Fatal("another speaker at the address counted as this one")
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	dead := device(closed)
	closed.Close()

	if gone, _ := peerGone(t.Context(), dead); !gone {
		t.Fatal("a closed port counted as there")
	}
}
