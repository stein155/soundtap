// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"net/http"
	"os/exec"
	"time"

	"github.com/stein155/soundtap/app/internal/childproc"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/soloist"
)

// soloistDownloadTimeout bounds one download of Spotify's player, about 13 MB.
const soloistDownloadTimeout = 10 * time.Minute

// startSoloistSetup keeps Spotify's own player and the owner's key in place (/api/spotify/setup)
// and returns the setup, whose Hooks the player's runner fills before it runs.
func startSoloistSetup(ctx context.Context, hooks soloist.Hooks, log *slog.Logger) *soloist.Setup {
	client := &http.Client{Transport: safehttp.SafeTransport(), Timeout: soloistDownloadTimeout}
	asSpotify := func(cmd *exec.Cmd) error { return childproc.RunAs(cmd, soloist.User) }

	setup := soloist.New(hooks, client, asSpotify, log)

	safego.Go("soloist setup", func() { setup.Run(ctx) })

	return setup
}

// soloistHooks are the player's runner as the setup sees it. Until the runner is in,
// nothing runs the player: there is nothing to stop or start, and it never plays.
func soloistHooks() soloist.Hooks {
	return soloist.Hooks{
		Restart:    func() {},
		Stop:       func() {},
		Playing:    func() bool { return false },
		Connected:  nil,
		KeyRefused: nil,
	}
}
