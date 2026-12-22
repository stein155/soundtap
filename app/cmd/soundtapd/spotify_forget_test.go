// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stein155/soundtap/app/internal/rootd"
)

// spotifyRig is what spotifyBehindHelper sets up.
type spotifyRig struct {
	nvDir, login, systemDir string
	helper                  *rootd.Client
}

// spotifyBehindHelper is a speaker whose Spotify login soundtapd cannot reach itself and
// soundtap-root can: soundtapd's own path to it fails, as it does in librespot's 0700
// directory, whatever user runs the test. It returns the volume, the login's path and the
// Spotify system directory soundtapd's own path fails on, and the client of that
// soundtap-root.
func spotifyBehindHelper(t *testing.T) spotifyRig {
	t.Helper()
	// A short directory: a socket path is limited to about 100 bytes.
	dir, err := os.MkdirTemp("", "sp") //nolint:usetesting // see above.
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	nvDir := filepath.Join(dir, "nv")
	login := filepath.Join(nvDir, "spotify", "system", "credentials.json")
	must(t, os.MkdirAll(filepath.Dir(login), 0o700))
	must(t, os.WriteFile(login, []byte("{}"), 0o600))

	notADirectory := filepath.Join(dir, "file")
	must(t, os.WriteFile(notADirectory, nil, 0o600))

	socket := filepath.Join(dir, "sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	must(t, err)

	server := rootd.NewServer(slog.New(slog.DiscardHandler), os.Getuid(), os.Getgid())
	server.NV, server.RAMLog = nvDir, filepath.Join(dir, "soundtap.log")
	server.Lookup = func(string) (int, int, error) { return os.Getuid(), os.Getgid(), nil }
	server.Chown = func(string, int, int) error { return nil }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- server.Serve(ctx, listener) }()

	t.Cleanup(func() {
		cancel()

		err := <-done
		if err != nil {
			t.Error(err)
		}
	})

	return spotifyRig{nvDir: nvDir, login: login, systemDir: notADirectory, helper: rootd.NewClient(socket)}
}

// Disconnect Spotify goes through soundtap-root: soundtapd's user cannot remove a file in
// librespot's directory. No login stored is a success.
func TestForgetSpotifyThroughRootHelper(t *testing.T) {
	t.Parallel()

	rig := spotifyBehindHelper(t)
	login, systemDir, helper := rig.login, rig.systemDir, rig.helper

	for _, step := range []string{"stored login", "none stored"} {
		err := spotifyAccount{dir: filepath.Dir(systemDir), systemDir: systemDir, helper: helper}.Forget()
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		_, err = os.Lstat(login)
		if !os.IsNotExist(err) {
			t.Fatalf("%s: login left: %v", step, err)
		}
	}
}

// A factory reset takes the Spotify login with it, through soundtap-root.
func TestFactoryResetRemovesSpotifyLoginThroughRootHelper(t *testing.T) {
	t.Parallel()

	rig := spotifyBehindHelper(t)
	nvDir, login, helper := rig.nvDir, rig.login, rig.helper
	home := filepath.Join(nvDir, "soundtap")
	must(t, os.MkdirAll(home, 0o700))

	terminated := false

	factoryReset(t.Context(), home, filepath.Join(nvDir, "wifi.conf"), helper, slog.New(slog.DiscardHandler),
		func() { terminated = true })

	_, err := os.Lstat(login)
	if !os.IsNotExist(err) || !terminated {
		t.Errorf("login left: %v; terminated %v", err, terminated)
	}
}
