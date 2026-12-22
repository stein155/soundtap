// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package stu

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/stein155/soundtap/app/internal/modeltable"
)

// bosePackage is one of Bose's own packages as testdata/bose-packages.json records it: the
// module chain and sizes read from the real package's headers.
type bosePackage struct {
	Name    string       `json:"name"`
	File    string       `json:"file"`
	Size    int64        `json:"size"`
	SHA256  string       `json:"sha256"`
	Modules []boseModule `json:"modules"`
}

// boseModule is one module of a package: its name and the size its header gives.
type boseModule struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Stamp string `json:"stamp"` // the version and boards in the header, on ubi.img
}

// boseTable is testdata/bose-packages.json.
type boseTable struct {
	Comment  string        `json:"comment"`
	Source   string        `json:"source"`
	Packages []bosePackage `json:"packages"`
}

func bosePackages(t *testing.T) []bosePackage {
	t.Helper()

	raw, err := os.ReadFile("testdata/bose-packages.json")
	if err != nil {
		t.Fatal(err)
	}

	var table boseTable

	err = json.Unmarshal(raw, &table)
	if err != nil || len(table.Packages) == 0 {
		t.Fatalf("testdata/bose-packages.json: %v, %d packages", err, len(table.Packages))
	}

	return table.Packages
}

// takes reports whether a speaker on board takes pkg the way the web UI's way back does: the
// chain scans for that board, the package is for the board's model and the real ubi.img
// passes the board's size check. The chain is scanned over small modules under the real
// names, so without the board's own size; the real rootfs size is then held to the check the
// scan makes with it.
func takes(t *testing.T, board string, pkg *bosePackage) bool {
	t.Helper()

	names := make([]string, len(pkg.Modules))
	ubi, stamp := int64(0), ""

	for i, module := range pkg.Modules {
		names[i] = module.Name
		if module.Name == modUBI {
			ubi, stamp = module.Size, module.Stamp
		}
	}

	scanned, err := scanWith(bytes.NewReader(buildChain(t, names, nil)), nil, profilesFor(board), 0)
	if err != nil {
		return false
	}

	variant, _ := modeltable.VariantNamed(board)
	module := Module{
		Name: modUBI, Size: ubi, Target: scanned.Target, Targets: scanned.Targets, Native: false,
		Boards: BoardsStamped(stamp),
	}
	// After the size of a preview board's own package, the boards Bose stamped the rootfs for,
	// as install.BoardRefusal holds them (its boardStamp).
	own := BoardRootfs(board) != 0

	return checkSize(module, profilesFor(board), BoardRootfs(board)) == nil && module.Installable(variant.Model) &&
		(own || (ubi <= RootfsLimit(variant.Model) && module.Boards.Takes(board)))
}

// Every board takes Bose's own package for it: the four tested boards exactly what they took
// before the preview boards got a package of their own, and a preview board with such a
// package that one only. A smaller ubi.img of the same chain is another board's: lisa.sm2
// carries only the adapter's audio script, rhino.sm2 only the ST10's, and the generic sm2 and
// scm none for an adapter. Bose's stamp says so too, which is what keeps rhino.sm2 (@sm2/rhino)
// and lisa.sm2 (@sm2/lisa) off the Wireless Link, whose ceiling both pass. The SA-5 takes
// burns.sm2 and the generic sm2, whose root file systems hold the same, by size before any
// stamp (install.BoardRefusal says why). A host product's package (nelson, triode, marconi) is taken nowhere:
// the adapter goes back with its own lisa package, and stock updates the host from there.
func TestEachBoardTakesItsOwnBosePackage(t *testing.T) {
	t.Parallel()

	own := map[string][]string{
		"rhino": {"rhino.sm2"}, "binky": {"sm2"}, "ginger": {"ginger.sm2"},
		"spotty": {"scm"}, "mojo": {"scm"}, "taigan": {"scm"},
		"spotty3": {"sm2"}, "mojo3": {"sm2"}, "burns": {"sm2", "burns.sm2"},
		"lisa2": {"lisa.sm2"}, "lisa": {"lisa.scm"},
	}

	packages := bosePackages(t)

	for board, want := range own {
		for i := range packages {
			pkg := &packages[i]
			if got := takes(t, board, pkg); got != slices.Contains(want, pkg.Name) {
				t.Errorf("%s takes Bose's %s: %v, want %v", board, pkg.File, got, !got)
			}
		}
	}
}

// A preview board's own size is the ubi.img of the real package, and no other board has one.
func TestBoardRootfsIsTheRealPackage(t *testing.T) {
	t.Parallel()

	sizes := map[string]int64{}

	for _, pkg := range bosePackages(t) {
		for _, module := range pkg.Modules {
			if module.Name == modUBI {
				sizes[pkg.Name] = module.Size
			}
		}
	}

	own := map[string]string{
		"spotty3": "sm2", "mojo3": "sm2", "burns": "burns.sm2", "lisa2": "lisa.sm2", "lisa": "lisa.scm",
	}

	for _, variant := range modeltable.Variants {
		if got := BoardRootfs(variant.Name); got != sizes[own[variant.Name]] {
			t.Errorf("BoardRootfs(%s) = %d, want %d", variant.Name, got, sizes[own[variant.Name]])
		}
	}
}

// The scan itself holds Bose's ubi.img to the board's own size, and only on such a board.
func TestScanBoardRefusesAnotherSizeOnAPreviewBoard(t *testing.T) {
	t.Parallel()

	chain := buildChain(t, Expected, nil)

	_, err := ScanBoard(bytes.NewReader(chain), nil, "spotty3")
	if !errors.Is(err, errRootfsBoard) {
		t.Errorf("ScanBoard on spotty3 of a small ubi.img: %v, want %v", err, errRootfsBoard)
	}

	_, err = ScanBoard(bytes.NewReader(chain), nil, "rhino")
	if err != nil {
		t.Errorf("ScanBoard on rhino: %v", err)
	}
}

// A board without a chain of its own scans with the very table an empty board uses.
func TestTestedBoardsScanWithTheModelTable(t *testing.T) {
	t.Parallel()

	for _, board := range []string{
		"", "rhino", "spotty", "binky", "ginger", "bardeen", "mojo", "taigan",
		"spotty3", "mojo3", "lisa2", "lisa", "nope",
	} {
		got, want := profilesFor(board), profiles()
		if len(got) != len(want) {
			t.Fatalf("profilesFor(%q) has %d profiles, profiles() %d", board, len(got), len(want))
		}

		for name, base := range want {
			if other := got[name]; other.maxRootfs != base.maxRootfs || other.target != base.target ||
				other.magic != base.magic || other.native != base.native || !slices.Equal(other.modules, base.modules) {
				t.Errorf("profilesFor(%q)[%q] differs from profiles()", board, name)
			}
		}
	}
}
