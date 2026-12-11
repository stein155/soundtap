// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package panel

import (
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
)

func memoInfo() npInfo {
	info := infoOf(playingNow("TUNEIN", "NPO Radio 2", "Sun Goes Down", "Robin Schulz", "PLAY_STATE"), "Keuken")
	for slot := 1; slot <= 6; slot++ {
		info.presets = append(info.presets, speaker.Preset{
			Slot: slot, Name: "Station", StationID: "s12345", Source: "TUNEIN", Type: "stationurl",
			Location: "/v1/playback/station/s12345", Logo: "http://cdn-profiles.tunein.com/s12345/images/logoq.png",
		})
	}

	return info
}

// The memo hands back the frame it drew while nothing on the screen changed, and draws
// again when anything it is drawn from does, the presets included.
func TestPlayingMemoRedrawsOnlyOnChange(t *testing.T) {
	t.Parallel()

	info, corner := memoInfo(), noCorner()
	moment := viewAt(time.Unix(600, 0), time.Second, false)

	var memo playingMemo

	first := memo.playing(&info, &corner, 61000, 214000, &moment)
	if again := memo.playing(&info, &corner, 61400, 214000, &moment); &again[0] != &first[0] {
		t.Fatal("redrawn within the same second")
	}

	changes := map[string]func(*npInfo, *int){
		"track":  func(i *npInfo, _ *int) { np := *i.np; np.Track = "Other"; i.np = &np },
		"second": func(_ *npInfo, pos *int) { *pos += 1000 },
		"preset": func(i *npInfo, _ *int) {
			i.presets = append([]speaker.Preset(nil), i.presets...)
			i.presets[2].Name = "Renamed"
		},
		"pairing": func(i *npInfo, _ *int) { i.pairing = true },
	}
	for name, change := range changes {
		next, pos := memoInfo(), 61000
		change(&next, &pos)

		var m playingMemo

		before := m.playing(&info, &corner, 61000, 214000, &moment)
		if after := m.playing(&next, &corner, pos, 214000, &moment); &after[0] == &before[0] {
			t.Errorf("%s: not redrawn", name)
		}
	}
}

// BenchmarkPlayingMemoHit is one panel frame that changes nothing, ten a second on an ST20.
func BenchmarkPlayingMemoHit(b *testing.B) {
	info, corner := memoInfo(), noCorner()
	moment := viewAt(time.Unix(600, 0), time.Second, false)

	var memo playingMemo

	memo.playing(&info, &corner, 61000, 214000, &moment)
	b.ReportAllocs()

	for b.Loop() {
		memo.playing(&info, &corner, 61000, 214000, &moment)
	}
}
