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

// A stream URL the user gave that is a .pls or .m3u, as a station's site offers it, shows
// the song of the stream the playlist names, which is what the player plays. The
// playlist itself carries no ICY title.
func TestOwnPlaylistShowsItsStreamsICYTitle(t *testing.T) {
	t.Parallel()

	const meta = "StreamTitle='Artiest - Titel';"

	const metaint = 16

	block := append([]byte{byte((len(meta) + 15) / 16)}, meta...)
	block = append(block, make([]byte, (len(meta)+15)/16*16-len(meta))...)

	mux := http.NewServeMux()
	mux.HandleFunc("/live.mp3", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Icy-Metaint", strconv.Itoa(metaint))
		_, _ = w.Write(make([]byte, metaint))
		_, _ = w.Write(block)
	})

	lan := httptest.NewUnstartedServer(mux)

	var err error

	lan.Listener, err = new(net.ListenConfig).Listen(t.Context(), "tcp", lanAddr(t)+":0")
	if err != nil {
		t.Fatal(err)
	}

	mux.HandleFunc("/listen.pls", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-scpls")
		_, _ = w.Write([]byte("[playlist]\nNumberOfEntries=1\nFile1=" + lan.URL + "/live.mp3\nLength1=-1\n"))
	})
	mux.HandleFunc("/listen.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Station\n" + lan.URL + "/live.mp3\n"))
	})

	lan.Start()
	defer lan.Close()

	enricher := New(nil, new(tunein.Client))

	for _, list := range []string{"/listen.pls", "/listen.m3u"} {
		ent := enricher.streamTrack(lan.URL + list)
		if ent.artist != "Artiest" || ent.song != "Titel" {
			t.Errorf("%s: artist %q song %q, want Artiest and Titel", list, ent.artist, ent.song)
		}
	}
}
