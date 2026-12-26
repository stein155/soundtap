// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/web"
)

// afterReset is what a reset test reads back: the presets and the language.
type afterReset struct {
	Presets  []map[string]any
	Settings resetSettings
}

// resetSettings is the part of GET /api/settings a reset test asserts on.
type resetSettings struct {
	Language string `json:"language"`
}

func readBack(t *testing.T, handler http.Handler) afterReset {
	t.Helper()

	var after afterReset
	decodeBody(t, do(t, handler, "GET", "/api/presets", ""), &after.Presets)
	decodeBody(t, do(t, handler, "GET", "/api/settings", ""), &after.Settings)

	return after
}

func TestFactoryResetClearsPresetsAndSettings(t *testing.T) {
	t.Parallel()

	srv, _, dir := newServerSrv(t)
	handler := srv.Handler()
	do(t, handler, "PUT", "/api/presets/1", `{"stationId":"s111","name":"One"}`)
	do(t, handler, "PUT", "/api/settings", `{"name":"Keuken","language":"nl"}`)

	if rec := do(t, handler, "POST", "/api/factory-reset", `{"confirm":true}`); rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}

	after := readBack(t, handler)

	if len(after.Presets) != 0 {
		t.Errorf("presets survived the reset: %+v", after.Presets)
	}

	if after.Settings.Language != "en" {
		t.Errorf("language = %q, want the default", after.Settings.Language)
	}
	// The name goes too. A box that still answers to "Keuken" after a factory reset
	// has not been reset; soundtapd derives the out-of-box name again on restart.
	if name := settings.Open(filepath.Join(dir, "settings.json")).Get().Name; name != "" {
		t.Errorf("name = %q, want it cleared", name)
	}
}

func TestFactoryResetAlwaysClearsSettings(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	hardwareReset := false

	srv.ReconfigureForTest(func(o *web.Options) {
		o.Setup.FactoryReset = func() error {
			hardwareReset = true

			return nil
		}
	})
	handler := srv.Handler()
	do(t, handler, "PUT", "/api/presets/1", `{"stationId":"s111","name":"One"}`)
	do(t, handler, "PUT", "/api/settings", `{"language":"nl"}`)

	if rec := do(t, handler, "POST", "/api/factory-reset", `{"confirm":true}`); rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}

	after := readBack(t, handler)

	if len(after.Presets) != 0 {
		t.Errorf("presets survived: %+v", after.Presets)
	}

	if after.Settings.Language != "en" {
		t.Errorf("language = %q, want the default", after.Settings.Language)
	}

	if !hardwareReset {
		t.Error("factory reset did not run the on-speaker reset")
	}
}

// A POST that never said "yes" must not wipe anything.
func TestFactoryResetNeedsConfirmation(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	do(t, handler, "PUT", "/api/presets/1", `{"stationId":"s111","name":"One"}`)

	for _, body := range []string{`{}`, `{"confirm":false}`, `{"keepSettings":true}`} {
		if rec := do(t, handler, "POST", "/api/factory-reset", body); rec.Code != 400 {
			t.Fatalf("body %s gave %d, want 400", body, rec.Code)
		}
	}

	after := readBack(t, handler)

	if len(after.Presets) != 1 {
		t.Fatalf("an unconfirmed reset cleared presets: %+v", after.Presets)
	}
}
