// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package stu

import (
	"strings"

	"github.com/stein155/soundtap/app/internal/modeltable"
)

// BoardSet is a set of the model table's variants, one bit per entry of modeltable.Variants,
// plus a bit saying the header named boards at all. A bit set and not a list keeps Module small
// enough to pass by value.
type BoardSet uint32

// maxBoards is how many of the table's variants a set holds; boardsStamped takes the last bit.
const maxBoards = 31

// boardsStamped marks a set read from a header that names boards, known to the table or not.
const boardsStamped BoardSet = 1 << maxBoards

// BoardsStamped reads the boards Bose stamps after the version in a payload's header:
// "27.0.6.46330.5043500@sm2/rhino" is the ST10's ubi.img, "@sm2/spotty+mojo+binky" the generic
// sm2 one. Bose names a board by its stock variant and module type; the boards SoundTap names
// apart under the same stock variant carry a digit (an sm2 spotty is spotty3, an sm2 lisa lisa2),
// which is dropped to match. Zero when the version names no boards.
func BoardsStamped(version string) BoardSet {
	_, stamp, found := strings.Cut(version, "@")
	if !found {
		return 0
	}

	moduleType, names, found := strings.Cut(stamp, "/")
	if !found || moduleType == "" || names == "" {
		return 0
	}

	set := boardsStamped

	for name := range strings.SplitSeq(names, "+") {
		for i := range modeltable.Variants {
			v := &modeltable.Variants[i]
			if i < maxBoards && v.ModuleType == moduleType && strings.TrimRight(v.Name, "0123456789") == name {
				set |= 1 << i
			}
		}
	}

	return set
}

// Stamped reports whether the header named boards at all.
func (b BoardSet) Stamped() bool { return b&boardsStamped != 0 }

// Has reports whether board, as the model table names it, is in the set.
func (b BoardSet) Has(board string) bool {
	for i := range modeltable.Variants {
		v := &modeltable.Variants[i]
		if v.Name == board {
			return i < maxBoards && b&(1<<i) != 0
		}
	}

	return false
}

// Takes reports whether Bose's payload with this set is for board: an unstamped one is for any
// board, a stamped one only for the boards it names. A stamp naming no board the model table
// knows is for none of them: a board SoundTap does not know is not this one.
func (b BoardSet) Takes(board string) bool { return !b.Stamped() || b.Has(board) }

// Names lists the set's boards as the model table names them.
func (b BoardSet) Names() []string {
	var names []string

	for i := range modeltable.Variants {
		v := &modeltable.Variants[i]
		if i < maxBoards && b&(1<<i) != 0 {
			names = append(names, v.Name)
		}
	}

	return names
}
