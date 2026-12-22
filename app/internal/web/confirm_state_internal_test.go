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

	state := ""
	srv.confirmState = func() string { return state }

	if got, ok := srv.versionData()["confirm"]; ok {
		t.Errorf("confirm = %v before any request, want it absent", got)
	}

	state = "confirmed"

	if got := srv.versionData()["confirm"]; got != "confirmed" {
		t.Errorf("confirm = %v, want confirmed", got)
	}
}
