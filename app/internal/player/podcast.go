// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"context"
	"fmt"
	"net/http"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

// podcastClient follows an episode's address to its file. A feed is written by a stranger,
// so unlike a media server's file or a station of the user's own nothing on the home network
// is reached: every hop must be on the public internet.
//
//nolint:gochecknoglobals // built once
var podcastClient = &http.Client{Timeout: playlistTimeout, Transport: safehttp.SafeTransport()}

// podcastOn reports whether the file to play is a podcast's episode.
func (l *loop) podcastOn() bool { return l.sp.Podcast().Track != nil }

// podcastFile is where the episode at address really is. Podcast hosts count downloads over
// several redirects, and often sign the last one for a few hours, so it is asked for at each
// start. A refused or failed hop is an error, never a reason to let ffmpeg try by itself.
// The question carries SoundTap's name, as the feed's does: Acast answers 403 to Go's own
// User-Agent. It is a GET, because hosts answer HEAD with something else than the file.
func podcastFile(ctx context.Context, client *http.Client, address string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("episode: %w", err)
	}

	req.Header.Set("User-Agent", "SoundTap/1.0")

	resp, err := safehttp.Do(ctx, client, req)
	if err != nil {
		return "", fmt.Errorf("episode: %w", err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return "", safehttp.HTTPStatusError{URL: safehttp.LogURL(address), Status: resp.StatusCode}
	}

	return resp.Request.URL.String(), nil
}
