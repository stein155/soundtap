// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package nowplaying

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stein155/soundtap/app/internal/tunein"
)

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

// A stream URL the user gave on the home network shows its ICY title, UTF-8 intact; a
// loopback one (the speaker's own admin API) stays out of reach.
func TestOwnLANStreamShowsItsICYTitle(t *testing.T) {
	t.Parallel()

	const meta = "StreamTitle='Artiest É - RONDÉ Café Ünï € ☕';"

	const metaint = 16

	block := append([]byte{byte((len(meta) + 15) / 16)}, meta...)
	block = append(block, make([]byte, (len(meta)+15)/16*16-len(meta))...)

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Icy-Metaint", strconv.Itoa(metaint))
		_, _ = w.Write(make([]byte, metaint))
		_, _ = w.Write(block)
	})

	lan := httptest.NewUnstartedServer(handler)

	var err error

	lan.Listener, err = new(net.ListenConfig).Listen(t.Context(), "tcp", lanAddr(t)+":0")
	if err != nil {
		t.Fatal(err)
	}

	lan.Start()
	defer lan.Close()

	enricher := New(nil, new(tunein.Client))

	ent := enricher.streamTrack(lan.URL + "/live.mp3")
	if ent.artist != "Artiest É" || ent.song != "RONDÉ Café Ünï € ☕" {
		t.Errorf("LAN stream: artist %q song %q", ent.artist, ent.song)
	}

	loop := httptest.NewServer(handler)
	defer loop.Close()

	if ent := enricher.streamTrack(loop.URL + "/live.mp3"); ent.song != "" {
		t.Errorf("loopback stream was read: %q", ent.song)
	}
}
