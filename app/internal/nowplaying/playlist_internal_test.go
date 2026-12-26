// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package nowplaying

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/tunein"
)

// fakeWeb answers TuneIn, a station's playlist and the stream it names.
type fakeWeb struct{}

func (fakeWeb) RoundTrip(r *http.Request) (*http.Response, error) {
	const meta = "StreamTitle='Artiest - Titel';"

	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r}

	switch r.URL.Host {
	case "opml.radiotime.com":
		resp.Body = io.NopCloser(strings.NewReader("https://pls.example/pls/KINKAAC2.pls\n"))
	case "pls.example":
		resp.Body = io.NopCloser(strings.NewReader("[playlist]\nFile1=https://edge.example/KINKAAC2_SC\n"))
	case "edge.example":
		block := append([]byte{byte((len(meta) + 15) / 16)}, meta...)
		block = append(block, make([]byte, (len(meta)+15)/16*16-len(meta))...)

		resp.Header.Set("Icy-Metaint", strconv.Itoa(16))
		resp.Body = io.NopCloser(strings.NewReader(string(make([]byte, 16)) + string(block)))
	default:
		resp.StatusCode = http.StatusNotFound
		resp.Body = io.NopCloser(strings.NewReader(""))
	}

	return resp, nil
}

// A station TuneIn lists only by a .pls (KINK) shows the song of the stream the playlist
// names: the playlist itself carries no ICY title.
func TestStationListedByPlaylistShowsItsSong(t *testing.T) {
	t.Parallel()

	enricher := New(nil, tunein.New().WithTransport(fakeWeb{}))
	enricher.stream = &http.Client{Transport: fakeWeb{}}

	ent := enricher.streamTrack("s210430")
	if ent.artist != "Artiest" || ent.song != "Titel" {
		t.Errorf("artist %q song %q, want Artiest and Titel", ent.artist, ent.song)
	}
}
