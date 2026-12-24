// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"log/slog"
	"testing"

	"github.com/stein155/soundtap/app/internal/update"
)

// GET /api/version says where the wait for the hold stands, and nothing before one.
func TestVersionSaysWhereTheConfirmationStands(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.log = slog.New(slog.DiscardHandler)
	srv.update = update.New("app-v0.1.0", srv.log)

	state, action := "", ""
	srv.confirmState = func() (string, string) { return state, action }

	if got, ok := srv.versionData()["confirm"]; ok {
		t.Errorf("confirm = %v before any request, want it absent", got)
	}

	state, action = "waiting", "POST /api/wifi"

	if got := srv.versionData()["confirmAction"]; got != "POST /api/wifi" {
		t.Errorf("confirmAction = %v while a Wi-Fi join waits, want POST /api/wifi", got)
	}

	state, action = "confirmed", ""

	if got := srv.versionData()["confirm"]; got != "confirmed" {
		t.Errorf("confirm = %v, want confirmed", got)
	}

	if got, ok := srv.versionData()["confirmAction"]; ok {
		t.Errorf("confirmAction = %v after the wait, want it absent", got)
	}
}
