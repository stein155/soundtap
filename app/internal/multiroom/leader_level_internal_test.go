// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import "testing"

// A leader held at its maximum volume (ADR 0156) measures the group slider's next step
// from the level last asked, as one held at 100 does: the followers move by each step
// once, not again by the distance past the maximum.
func TestLeaderLevelAtTheMaximum(t *testing.T) {
	t.Parallel()

	var group Group

	group.NoteAsked(60)

	if got := group.LeaderLevel(40, 40); got != 60 {
		t.Fatalf("at its maximum 40: %d, want the asked 60", got)
	}

	if got := group.LeaderLevel(40, 100); got != 40 {
		t.Fatalf("without a maximum, moved elsewhere: %d, want 40", got)
	}
}
