// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func tag(s string) string { return hex.EncodeToString([]byte(s)) }

func coreItem(code, text string) string {
	return fmt.Sprintf(`<item><type>%s</type><code>%s</code><data encoding="base64">%s</data></item>`,
		tag("core"), tag(code), base64.StdEncoding.EncodeToString([]byte(text)))
}

func ssncItem(code string) string {
	return fmt.Sprintf(`<item><type>%s</type><code>%s</code></item>`, tag("ssnc"), tag(code))
}

func TestParseAirplayMeta(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()

	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	stream := ssncItem("mdst") +
		coreItem("minm", "Song Title") +
		coreItem("asar", "The Artist") +
		coreItem("asal", "The Album") +
		ssncItem("mden")

	parseAirplayMeta(ctx, strings.NewReader(stream), speaker, sinks, slog.New(slog.DiscardHandler))

	np, _ := speaker.NowPlaying(ctx)
	if np.Track != "Song Title" || np.Artist != "The Artist" {
		t.Fatalf("airplay meta = track=%q artist=%q, want Song Title / The Artist", np.Track, np.Artist)
	}
}

// A bundle with no title/artist must not clobber existing now-playing with blanks.
func TestParseAirplayMetaEmptyBundleNoClobber(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()
	speaker := speakerstate.New()
	_ = speaker.SetSource(ctx, "AIRPLAY")
	_ = speaker.SetTrackMeta(ctx, "AIRPLAY", "Keep", "Me", "")

	parseAirplayMeta(ctx, strings.NewReader(ssncItem("mdst")+ssncItem("mden")), speaker, sinks, slogDiscard())

	np, _ := speaker.NowPlaying(ctx)
	if np.Track != "Keep" || np.Artist != "Me" {
		t.Fatalf("empty bundle clobbered now-playing: track=%q artist=%q", np.Track, np.Artist)
	}
}

func slogDiscard() *slog.Logger { return slog.New(slog.DiscardHandler) }

// The pvol scale is shairport's, documented in metadata/core.c: 0.00 dB is full
// scale, -30.00 is minimum, -144.00 is mute, and it is linear on the iOS slider.
func TestAirplayVolumePercent(t *testing.T) {
	t.Parallel()

	cases := []struct {
		payload string
		want    int
		ok      bool
	}{
		{"0.00,0.00,0.00,0.00", 100, true},
		{"-30.00,0.00,0.00,0.00", 0, true},
		{"-15.00,0.00,0.00,0.00", 50, true},
		{"-144.00,0.00,0.00,0.00", 0, true}, // mute
		{"-7.50,0.00,0.00,0.00", 75, true},
		{"3.00,0.00,0.00,0.00", 100, true}, // above full scale clamps
		{"", 0, false},
		{"not-a-number,0,0,0", 0, false},
		{"nan,0.00,0.00,0.00", 0, false}, // parses as a float, but names no level
	}
	for _, c := range cases {
		got, ok := airplayVolumePercent(c.payload)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("airplayVolumePercent(%q) = (%d,%v); want (%d,%v)", c.payload, got, ok, c.want, c.ok)
		}
	}
}

func TestAirplayStartupVolume(t *testing.T) {
	t.Parallel()

	conf, err := os.ReadFile("../../../os/overlay/etc/shairport-sync.conf")
	if err != nil {
		t.Fatal(err)
	}

	// Shairport emits the configured default as pvol before a late sender volume.
	match := regexp.MustCompile(`(?m)^\s*default_airplay_volume\s*=\s*(-?\d+\.\d+);`).FindSubmatch(conf)
	if match == nil {
		t.Fatal("missing AirPlay default, shairport would start at -24 dB")
	}

	ctx := context.Background()
	spk := speakerstate.New()

	err = spk.SetVolume(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}

	spk.MarkMuted("lpm")

	log := slog.New(slog.DiscardHandler)

	for _, db := range []string{string(match[1]), "-144.00"} {
		if !airplayVolumeItem(ctx, spk, nil, db+",0,0,0", log) || !spk.Muted() || spk.StatusSnapshot().Volume != 0 {
			t.Fatalf("startup pvol %s did not preserve muted zero", db)
		}
	}

	// A genuine sender setting of 20 must still work.
	if !airplayVolumeItem(ctx, spk, nil, "-24.00,0,0,0", log) || spk.StatusSnapshot().Output() != 20 {
		t.Fatal("sender volume 20 ignored")
	}
}

// A sender's slider at full goes no louder than the owner's maximum volume (ADR 0156).
func TestAirplayVolumeHoldsTheMaximum(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	spk := speakerstate.New()

	err := spk.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	err = spk.SetVolumeMax(ctx, 40)
	if err != nil {
		t.Fatal(err)
	}

	if !airplayVolumeItem(ctx, spk, nil, "0.00,0,0,0", slog.New(slog.DiscardHandler)) {
		t.Fatal("pvol refused")
	}

	if got := spk.StatusSnapshot().Volume; got != 40 {
		t.Fatalf("volume = %d, want the maximum 40", got)
	}
}

// End to end: a sender moving its slider must move our master volume, which is
// what makes the Home app, Control Center and the phone's volume keys work while
// shairport itself stays at ignore_volume_control.
func TestParseAirplayMetaAppliesSenderVolume(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()

	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	err = speaker.SetVolume(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}

	stream := fmt.Sprintf(`<item><type>%s</type><code>%s</code><data encoding="base64">%s</data></item>`,
		tag("ssnc"), tag("pvol"),
		base64.StdEncoding.EncodeToString([]byte("-15.00,0.00,0.00,0.00")))

	parseAirplayMeta(ctx, strings.NewReader(stream), speaker, sinks, slog.New(slog.DiscardHandler))

	if got := speaker.StatusSnapshot().Volume; got != 50 {
		t.Fatalf("volume after pvol -15.00 dB = %d, want 50", got)
	}
}

// A pvol read after another source took over must not move that source's volume.
func TestParseAirplayMetaIgnoresSenderVolumeAfterSourceSwitch(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()
	speaker := speakerstate.New()
	_ = speaker.SetSource(ctx, "AIRPLAY")
	_ = speaker.SetVolume(ctx, 14)
	_ = speaker.SetSource(ctx, "SPOTIFY")
	stream := fmt.Sprintf(`<item><type>%s</type><code>%s</code><data encoding="base64">%s</data></item>`,
		tag("ssnc"), tag("pvol"), base64.StdEncoding.EncodeToString([]byte("0.00,0,0,0")))

	parseAirplayMeta(ctx, strings.NewReader(stream), speaker, sinks, slogDiscard())

	if got := speaker.StatusSnapshot().Volume; got != 14 {
		t.Fatalf("volume after stale pvol = %d, want 14", got)
	}
}

// A pause from the sender has to reach /api/now, and must not touch a source that took over.
func TestParseAirplayMetaFollowsSenderPause(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()
	discard := slog.New(slog.DiscardHandler)

	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	status := func(code string) string {
		parseAirplayMeta(ctx, strings.NewReader(ssncItem(code)), speaker, sinks, discard)

		return speaker.StatusSnapshot().PlayStatus
	}
	for _, testCase := range []struct{ code, want string }{
		{"pfls", statusPaused},
		{"prsm", "PLAY_STATE"},
		{"paus", statusPaused},
		{"pres", "PLAY_STATE"},
		{"pfls", statusPaused},
		{"pffr", "PLAY_STATE"},
	} {
		if got := status(testCase.code); got != testCase.want {
			t.Errorf("after %s: %s, want %s", testCase.code, got, testCase.want)
		}
	}

	err = speaker.SetSource(ctx, "TUNEIN")
	if err != nil {
		t.Fatal(err)
	}

	before := speaker.StatusSnapshot().PlayStatus
	if got := status("pfls"); got != before {
		t.Errorf("a late flush changed the source that took over: %s, was %s", got, before)
	}
}

// A flush after `pres` is a seek, not a pause: nothing follows it to lift a pause.
func TestParseAirplayMetaResumeThenFlushPlays(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	stream := ssncItem("paus") + ssncItem("pres") + ssncItem("pfls")
	parseAirplayMeta(ctx, strings.NewReader(stream), speaker, sinks, slog.New(slog.DiscardHandler))

	if got := speaker.StatusSnapshot().PlayStatus; got != "PLAY_STATE" {
		t.Errorf("after paus, pres, pfls: %s, want PLAY_STATE", got)
	}
}

// A sender that seeks with a flush alone (OwnTone, Music Assistant) sends no resume: the
// session shows playing again once sound comes off the bus after the flush. A flush the
// stream stays silent after, a pause the classic way, stays paused.
func TestParseAirplayMetaFlushThenSoundPlays(t *testing.T) {
	t.Parallel()

	for name, sounds := range map[string]bool{"sound after the flush": true, "silence after the flush": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sinks, _ := testSinks(t)
			ctx := context.Background()
			speaker := speakerstate.New()

			err := speaker.SetSource(ctx, "AIRPLAY")
			if err != nil {
				t.Fatal(err)
			}

			var blocks atomic.Uint64

			sinks.busSound = func() uint64 {
				if sounds {
					return blocks.Add(airplayFlushSound)
				}

				return blocks.Load()
			}

			parseAirplayMeta(ctx, strings.NewReader(ssncItem("pfls")), speaker, sinks, slog.New(slog.DiscardHandler))

			if got := speaker.StatusSnapshot().PlayStatus; got != statusPaused {
				t.Fatalf("after the flush: %s, want %s", got, statusPaused)
			}

			want, deadline := statusPaused, time.Now().Add(2*time.Second)
			if sounds {
				want = "PLAY_STATE"
			}

			for speaker.StatusSnapshot().PlayStatus != want && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}

			if got := speaker.StatusSnapshot().PlayStatus; got != want {
				t.Fatalf("2 s after the flush: %s, want %s", got, want)
			}
		})
	}
}

// rateControl is per session: after an AirPlay 2 session ends, a classic sender's flush pauses.
func TestParseAirplayMetaFlushPausesInNextSession(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	ctx := context.Background()
	speaker := speakerstate.New()

	err := speaker.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	stream := ssncItem("paus") + ssncItem("pres") + ssncItem("pend") + ssncItem("pbeg") + ssncItem("pfls")
	parseAirplayMeta(ctx, strings.NewReader(stream), speaker, sinks, slog.New(slog.DiscardHandler))

	if got := speaker.StatusSnapshot().PlayStatus; got != statusPaused {
		t.Errorf("flush in a new session: %s, want %s", got, statusPaused)
	}
}

func TestAirplayProgress(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		in       string
		pos, dur int
		ok       bool
	}{
		{"1000/45100/2206000", 1000, 50000, true},
		{"4294967196/44000/2204900", 1000, 50000, true}, // wrapped past 32 bits
		{"1/2", 0, 0, false},
		{"a/b/c", 0, 0, false},
	} {
		pos, dur, ok := airplayProgress(testCase.in)
		if pos != testCase.pos || dur != testCase.dur || ok != testCase.ok {
			t.Errorf("%q = %d, %d, %v", testCase.in, pos, dur, ok)
		}
	}
}

func ssncData(code, text string) string {
	return fmt.Sprintf(`<item><type>%s</type><code>%s</code><data encoding="base64">%s</data></item>`,
		tag("ssnc"), tag(code), base64.StdEncoding.EncodeToString([]byte(text)))
}

// shairport-sync's disc says an AirPlay 2 connection closed. Only one from the session's
// sender, by its address from conn, tells the web server the sender left.
func TestParseAirplayMetaSenderLeft(t *testing.T) {
	t.Parallel()

	sinks, _ := testSinks(t)
	left := 0
	sinks.left = func() { left++ }

	stream := ssncData("disc", "192.0.2.20") + // before any session
		ssncData("conn", "192.0.2.20") +
		ssncData("disc", "192.0.2.31") + // another device's connection
		ssncItem("disc") // no address
	parseAirplayMeta(context.Background(), strings.NewReader(stream), speakerstate.New(), sinks,
		slog.New(slog.DiscardHandler))

	if left != 0 {
		t.Fatalf("left told %d times before the sender's own disc, want 0", left)
	}

	stream = ssncData("conn", "192.0.2.20") +
		ssncData("disc", "192.0.2.20")
	parseAirplayMeta(context.Background(), strings.NewReader(stream), speakerstate.New(), sinks,
		slog.New(slog.DiscardHandler))

	if left != 1 {
		t.Fatalf("left told %d times, want 1", left)
	}
}
