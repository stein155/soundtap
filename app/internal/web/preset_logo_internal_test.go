// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/tunein"
)

// Presets taken over from stock carry no logo, or the speaker's display icon: reading the
// presets looks the logo up once and stores it.
func TestPresetWithoutLogoGetsItsLogo(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	state := speakerstate.New()

	err := state.StorePreset(ctx, 2, sourceTuneIn, "stationurl", speaker.StationLocation("s322692"),
		"Powerhitz", speaker.InternetRadioIcon)
	if err != nil {
		t.Fatal(err)
	}

	stub := new(describeStub)
	srv := testServer()
	srv.tunein = tunein.New().WithTransport(stub)
	srv.backend = state
	srv.log = slog.New(slog.DiscardHandler)

	stored, err := state.Presets(ctx)
	if err != nil {
		t.Fatal(err)
	}

	srv.fillPresetLogos(ctx, stored)
	srv.fillPresetLogos(ctx, stored) // a second read while the first lookup runs asks nothing new

	logo := func() string {
		presets, _ := state.Presets(ctx)

		return presets[0].Logo
	}

	deadline := time.Now().Add(5 * time.Second)
	for logo() == speaker.InternetRadioIcon && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	if got := logo(); !strings.Contains(got, "s322692") {
		t.Fatalf("logo = %q, want the station's logo", got)
	}

	if n := stub.calls.Load(); n != 1 {
		t.Errorf("Describe asked %d times, want 1", n)
	}
}
