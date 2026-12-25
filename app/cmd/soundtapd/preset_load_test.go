// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// A presets file soundtapd cannot read (EACCES here, EIO on a failing NAND) used to give
// an empty store that the next held preset key wrote over the owner's six presets. Now
// the store is read-only: the key press fails and the file is still there afterwards.
func TestUnreadablePresetsAreNotOverwritten(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 file")
	}

	path := filepath.Join(t.TempDir(), "presets.json")

	saved := []byte(`[{"slot":1,"stationId":"s1","name":"Radio 1"}]`)

	err := os.WriteFile(path, saved, 0o000)
	if err != nil {
		t.Fatal(err)
	}

	speaker := speakerstate.New()

	noStock := func() stockPresetSet { return stockPresets(filepath.Join(t.TempDir(), "Presets.xml")) }

	st := loadPresets(context.Background(), speaker, path, noStock, slog.New(slog.DiscardHandler))
	if st.LoadErr() == nil {
		t.Fatal("LoadErr = nil for an unreadable presets file")
	}

	err = speaker.Select(context.Background(), "TUNEIN", "stationurl", "/v1/playback/station/s2", "Two", "", "")
	if err != nil {
		t.Fatal(err)
	}

	stored, err := speaker.StoreCurrentAsPreset("PRESET_2")
	if err == nil || stored {
		t.Fatalf("store = %v, %v; want refused", stored, err)
	}

	err = os.Chmod(path, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if data, _ := os.ReadFile(path); !bytes.Equal(data, saved) {
		t.Fatalf("unreadable presets overwritten with %s", data)
	}
}

// An earlier build's held key stored what played under the name it played by, unchecked: a
// file's long title, or nothing. Such a preset is still in the file and comes back at the
// start, under a name a preset can hold, rather than going at every start.
func TestHeldPresetOfAnEarlierBuildLoads(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "presets.json")
	title := strings.Repeat("Symphony No. 9 ", 6)

	saved := `[{"slot":1,"stationId":"http://192.0.2.1/09.flac","source":"UPNP","type":"audioItem",` +
		`"location":"http://192.0.2.1/09.flac","name":"` + title + `"},` +
		`{"slot":2,"stationId":"s6712","source":"TUNEIN","type":"stationurl",` +
		`"location":"/v1/playback/station/s6712","name":""}]`

	err := os.WriteFile(path, []byte(saved), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	state := speakerstate.New()
	noStock := func() stockPresetSet { return stockPresets(filepath.Join(t.TempDir(), "Presets.xml")) }
	loadPresets(context.Background(), state, path, noStock, slog.New(slog.DiscardHandler))

	presets, _ := state.Presets(context.Background())
	want := map[int]string{1: strings.TrimSpace(title[:64]), 2: "s6712"}

	if len(presets) != len(want) {
		t.Fatalf("loaded %+v, want slots 1 and 2", presets)
	}

	for _, preset := range presets {
		if preset.Name != want[preset.Slot] {
			t.Errorf("preset %d named %q, want %q", preset.Slot, preset.Name, want[preset.Slot])
		}
	}
}
