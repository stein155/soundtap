// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package stu

import (
	"slices"
	"testing"

	"github.com/stein155/soundtap/app/internal/modeltable"
)

// Every board of the model table has a bit, and Bose's stamps name the boards they should:
// an sm2 spotty is the Series III (spotty3), an scm spotty the ST20.
func TestBoardsStamped(t *testing.T) {
	t.Parallel()

	if len(modeltable.Variants) > maxBoards {
		t.Fatalf("the model table has %d variants, a BoardSet holds %d", len(modeltable.Variants), maxBoards)
	}

	for stamp, want := range map[string][]string{
		"27.0.6.46330.5043500@sm2/spotty+mojo+binky":  {"spotty3", "mojo3", "binky"},
		"27.0.6.46330.5043500@scm/spotty+mojo+taigan": {"spotty", "mojo", "taigan"},
		"27.0.6.46330.5043500@sm2/rhino":              {"rhino"},
		"27.0.6.46330.5043500@sm2/lisa":               {"lisa2"},
		"27.0.6.46330.5043500@scm/lisa":               {"lisa"},
		"27.0.6.46330.5043500@sm2/unknown":            nil,
	} {
		got := BoardsStamped(stamp)
		if !got.Stamped() || !slices.Equal(sorted(got.Names()), sorted(want)) {
			t.Errorf("BoardsStamped(%q) = %v (stamped %v), want %v", stamp, got.Names(), got.Stamped(), want)
		}
	}

	if got := BoardsStamped("27.0.6.46330.5043500"); got.Stamped() || got.Has("rhino") {
		t.Errorf("an unstamped version read as %v", got.Names())
	}
}

func sorted(names []string) []string {
	return slices.Sorted(slices.Values(names))
}
