// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

// podcastClient follows an episode's address to its file. A feed is written by a stranger,
// so unlike a media server's file or a station of the user's own nothing on the home network
// is reached: every hop must be on the public internet.
//
//nolint:gochecknoglobals // built once
var podcastClient = &http.Client{Timeout: episodeTimeout, Transport: safehttp.SafeTransport()}

// episodeTimeout bounds the lookup of an episode's file, all its hops together. A feed's
// address often passes four or five download counters, each another host with its own DNS
// lookup, connection and TLS handshake: four round trips and the speaker's own handshake
// work. On a line with 500 ms round trips that is over two seconds a hop, more than the 8 s
// a playlist on the home network gets. The lookup ends when something else is selected
// (followRedirects), so the limit only bounds how long "buffering" may show.
const episodeTimeout = 20 * time.Second

// podcastOn reports whether the file to play is a podcast's episode.
func (l *loop) podcastOn() bool { return l.sp.Podcast().Track != nil }

// logURL is url as the log may name it: without the query of a podcast's episode, which may
// carry a private feed's token.
func (l *loop) logURL(url string) string {
	if l.private {
		return safehttp.LogPrivateURL(url)
	}

	return safehttp.LogURL(url)
}

// decoderLog is where the decoder's output goes in the log: for an episode, without the query
// of the address ffmpeg names when it cannot open it.
func (l *loop) decoderLog(log io.Writer) io.Writer {
	if l.private {
		return privateURLs{log}
	}

	return log
}

// privateURLs writes text with the query of every URL in it left out.
// ponytail: per write; ffmpeg writes a line at a time, so a URL split over two writes keeps its
// query. Buffer lines if a decoder ever writes in pieces.
type privateURLs struct{ w io.Writer }

func (p privateURLs) Write(data []byte) (int, error) {
	_, err := io.WriteString(p.w, safehttp.LogPrivateURL(string(data)))

	return len(data), err
}

// podcastFile is where the episode at address really is. Podcast hosts count downloads over
// several redirects, and often sign the last one for a few hours, so it is asked for at each
// start. A refused or failed hop is an error, never a reason to let ffmpeg try by itself.
// The question carries SoundTap's name, as the feed's does: Acast answers 403 to Go's own
// User-Agent. It is a GET, because hosts answer HEAD with something else than the file.
func podcastFile(ctx context.Context, client *http.Client, address string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("episode: %w", safehttp.HidePrivateURL(err))
	}

	req.Header.Set("User-Agent", "SoundTap/1.0")

	resp, err := safehttp.Do(ctx, client, req)
	if err != nil {
		return "", fmt.Errorf("episode: %w", safehttp.HidePrivateURL(err))
	}

	_ = resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return "", safehttp.HTTPStatusError{URL: safehttp.LogPrivateURL(address), Status: resp.StatusCode}
	}

	return resp.Request.URL.String(), nil
}
