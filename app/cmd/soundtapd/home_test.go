// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// One -home moves every persistent path, so a test or the simulator never touches /mnt/nv.
func TestLayoutForMovesEveryPersistentPath(t *testing.T) {
	t.Parallel()

	volume := t.TempDir()
	layout := layoutFor(filepath.Join(volume, "soundtap"))

	paths := map[string]string{
		"hostnameFile": layout.hostnameFile, "soundbarHome": layout.soundbarHome,
		"snapserverKeepDir": layout.snapserverKeepDir, "bcoImageMarker": layout.bcoImageMarker,
		"stockConfigPath": layout.stockConfigPath, "stockPresetsPath": layout.stockPresetsPath,
		"stockProfilesPath": layout.stockProfilesPath, "stockClockPath": layout.stockClockPath,
		"stockLocaltimePath": layout.stockLocaltimePath, "spotifyDir": layout.spotifyDir,
		"spotifySystemDir": layout.spotifySystemDir, "irUserMap": layout.irUserMap,
		"buttonsUserMap": layout.buttonsUserMap,
	}
	for name, path := range paths {
		if !strings.HasPrefix(path, volume+string(filepath.Separator)) {
			t.Errorf("%s = %q, not under %s", name, path, volume)
		}
	}
}

// The speaker's layout is unchanged: state under home, stock's files and the key maps on
// the volume above it.
func TestLayoutForDefaultHomeKeepsTheSpeakerPaths(t *testing.T) {
	t.Parallel()

	layout := layoutFor(defaultHome)
	for got, want := range map[string]string{
		layout.hostnameFile:       "/mnt/nv/soundtap/hostname",
		layout.soundbarHome:       "/mnt/nv/soundtap",
		layout.snapserverKeepDir:  "/mnt/nv/soundtap/snapserver",
		layout.bcoImageMarker:     "/mnt/nv/soundtap/bco-image",
		layout.stockConfigPath:    "/mnt/nv/BoseApp-Persistence/1/SystemConfigurationDB.xml",
		layout.stockPresetsPath:   "/mnt/nv/BoseApp-Persistence/1/Presets.xml",
		layout.stockProfilesPath:  "/mnt/nv/BoseApp-Persistence/1/NetworkProfiles.xml",
		layout.stockClockPath:     "/mnt/nv/BoseApp-Persistence/1/ClockDisplay.xml",
		layout.stockLocaltimePath: "/mnt/nv/localtime",
		layout.spotifyDir:         "/mnt/nv/spotify",
		layout.spotifySystemDir:   "/mnt/nv/spotify/system",
		layout.irUserMap:          "/mnt/nv/ir.map",
		layout.buttonsUserMap:     "/mnt/nv/buttons.map",
	} {
		if got != want {
			t.Errorf("default path %q, want %q", got, want)
		}
	}
}
