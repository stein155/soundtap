// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package install_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/install"
	"github.com/stein155/soundtap/app/internal/stu"
)

func TestModelFromVariants(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		variants []string
		want     string
	}{
		{[]string{"lisa", "spotty"}, "st20"},
		{[]string{" LISA\n"}, "st20"},
		{[]string{"rhino"}, "st10"},
		{[]string{"binky"}, "wla"},
		{[]string{"ginger"}, "st300"},
		{[]string{"mojo"}, "st20"}, // SoundTouch 30 Series I: the ST20's board
	} {
		got, err := install.ModelFromVariants(test.variants...)
		if err != nil || got != test.want {
			t.Errorf("install.ModelFromVariants(%q) = %q, %v; want %q", test.variants, got, err, test.want)
		}
	}

	for _, bad := range [][]string{{"rhino", "lisa"}, {"bardeen", "rhino"}, {"lisax"}, {}} {
		got, err := install.ModelFromVariants(bad...)
		if err == nil {
			t.Errorf("install.ModelFromVariants(%q) = %q, want an error", bad, got)
		}
	}
}

func TestBoardFromVariants(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		variants []string
		want     string
	}{
		{[]string{"burns"}, "burns"},
		{[]string{" LISA\n", "lisa"}, "lisa"},
		{[]string{"lisa", "spotty"}, ""}, // two names for one model are not one board
		{[]string{"lisax"}, ""},
		{[]string{}, ""},
	} {
		if got := install.BoardFromVariants(test.variants...); got != test.want {
			t.Errorf("install.BoardFromVariants(%q) = %q, want %q", test.variants, got, test.want)
		}
	}
}

// A preview board takes Bose's rootfs at the size of its own 27.0.6 package and at no other,
// a smaller one included; the tested board of the same model, and a speaker that cannot name
// its board, are held to the model's ceiling as before. Our own rootfs is held to the model's
// ceiling on every board.
func TestBoardRefusalHoldsARootfsToTheBoardsOwnPackage(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		model, board string
		size         int64
		refused      bool
	}{
		{"st10", "spotty3", 89653248, false},
		{"st10", "spotty3", 89128960, true}, // the adapter's
		{"st10", "spotty3", 86114304, true}, // the ST10's
		{"st10", "burns", 86114304, true},
		{"st10", "lisa2", 86114304, true},
		{"st20", "lisa", 84279296, true}, // the generic scm
		{"st10", "mojo3", 89653248, false},
		{"st10", "burns", 89653248, false},
		{"st10", "lisa2", 89128960, false},
		{"st10", "lisa2", 89653248, true},
		{"st20", "lisa", 89391104, false},
		{"st20", "lisa", 89653248, true},
		{"st10", "rhino", 86114304, false},
		{"st10", "rhino", 89128960, true},
		{"st10", "", 89128960, true},
		{"st20", "spotty", 84279296, false},
		{"st20", "spotty", 89391104, true},
		{"st20", "mojo", 89391104, true},
		{"st20", "taigan", 89391104, true},
		{"st20", "lisa2", 89128960, true}, // another model's board raises nothing
		{"wla", "binky", 89653248, false},
		{"st300", "ginger", 89653248, false},
	} {
		module := stu.Module{
			Name: "ubi.img", Size: test.size, Target: test.model, Targets: []string{test.model}, Native: false,
			Boards: 0,
		}

		err := install.BoardRefusal(test.model, test.board, module)
		if (err != nil) != test.refused {
			t.Errorf("install.BoardRefusal(%s, %q, %d bytes) = %v, want refused %v",
				test.model, test.board, test.size, err, test.refused)
		}
	}

	for size, refused := range map[int64]bool{86114304: false, 86114305: true, 89653248: true} {
		native := stu.Module{
			Name: "soundtap-rootfs", Size: size, Target: "st10", Targets: []string{"st10"}, Native: true, Boards: 0,
		}

		for _, board := range []string{"spotty3", "rhino"} {
			err := install.BoardRefusal("st10", board, native)
			if (err != nil) != refused {
				t.Errorf("install.BoardRefusal(st10, %s, our rootfs of %d bytes) = %v, want refused %v",
					board, size, err, refused)
			}
		}
	}
}

// Bose stamps its ubi.img with the boards it is for, and that is what tells apart the ST10's
// and the Wireless Link's packages: one module chain, and a ceiling on the Wireless Link that
// the ST10's smaller rootfs passes. The stamps are those of Bose's own 27.0.6 packages.
func TestBoardRefusalHoldsBosesRootfsToTheBoardsItIsStampedFor(t *testing.T) {
	t.Parallel()

	const (
		generic = "27.0.6.46330.5043500@sm2/spotty+mojo+binky"
		rhino   = "27.0.6.46330.5043500@sm2/rhino"
		ginger  = "27.0.6.46330.5043500@sm2/ginger"
		wla     = "SoundTouch Wireless Link Adapter (binky)"
	)

	for _, test := range []struct {
		model, board string
		size         int64
		stamp        string
		refusal      []string // what the refusal names, nil when the package is taken
	}{
		{"wla", "binky", 86114304, rhino, []string{"SoundTouch 10 (rhino)", wla}},
		{"wla", "", 86114304, rhino, []string{"SoundTouch 10 (rhino)", wla}},
		{"st10", "rhino", 89653248, generic, []string{
			"SoundTouch 20, SoundTouch 30, SoundTouch Wireless Link Adapter (spotty3, mojo3, binky)",
			"SoundTouch 10 (rhino)",
		}},
		{"st300", "bardeen", 89653248, ginger, []string{"SoundTouch 300 (ginger)", "Lifestyle 650 (bardeen)"}},
		{"st20", "spotty", 84279296, "27.0.6.46330.5043500@scm/lisa", []string{"SoundTouch adapter (lisa)"}},
		{"wla", "binky", 89653248, generic, nil},
		{"st10", "rhino", 86114304, rhino, nil},
		{"st300", "ginger", 89653248, ginger, nil},
		{"st20", "spotty", 84279296, "27.0.6.46330.5043500@scm/spotty+mojo+taigan", nil},
		{"st10", "spotty3", 89653248, generic, nil},
		{"st10", "rhino", 86114304, "27.0.6.46330.5043500", nil}, // no stamp: the ceiling alone
		// Only boards SoundTap does not know: for none of these speakers.
		{"st10", "rhino", 86114304, "27.0.6.46330.5043500@sm2/foo", []string{
			"for boards SoundTap does not know", "SoundTouch 10 (rhino)",
		}},
	} {
		module := stu.Module{
			Name: "ubi.img", Size: test.size, Target: test.model, Targets: []string{test.model}, Native: false,
			Boards: stu.BoardsStamped(test.stamp),
		}
		call := fmt.Sprintf("install.BoardRefusal(%s, %q, %q)", test.model, test.board, test.stamp)

		err := install.BoardRefusal(test.model, test.board, module)
		if test.refusal == nil {
			if err != nil {
				t.Errorf("%s = %v, want it taken", call, err)
			}

			continue
		}

		if !errors.Is(err, install.ErrAnotherBoardsPackage) {
			t.Errorf("%s = %v, want another board's package refused", call, err)

			continue
		}

		for _, want := range test.refusal {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s = %q, want it to name %q", call, err, want)
			}
		}
	}
	// Our own rootfs wears the generic stamp for stock's sake and is for every board.
	native := stu.Module{
		Name: "soundtap-rootfs", Size: 1 << 20, Target: "st10", Targets: []string{"st10"}, Native: true,
		Boards: stu.BoardsStamped(generic),
	}

	err := install.BoardRefusal("st10", "rhino", native)
	if err != nil {
		t.Errorf("install.BoardRefusal(st10, rhino, our rootfs) = %v, want it taken", err)
	}
}

// The models a stock package is for follow the boards Bose stamped its ubi.img for, as
// BoardRefusal does: the ST10's rhino.sm2 is the ST10's alone and the generic sm2 package the
// Wireless Link's, although both match the shared eight-module chain under both ceilings. The
// chain and size answer stays for an unstamped ubi.img, for a stamp naming only preview boards
// or boards the table does not know, and on a preview board with a Bose package of its own.
func TestStockModelsFollowTheStamp(t *testing.T) {
	t.Parallel()

	const generic = "27.0.6.46330.5043500@sm2/spotty+mojo+binky"

	for _, test := range []struct {
		stamp, board string
		want         string
	}{
		{"27.0.6.46330.5043500@sm2/rhino", "", "ST10"},
		{generic, "", "WLA"},
		{generic, "binky", "WLA"},
		{generic, "rhino", "WLA"},
		{"27.0.6.46330.5043500@sm2/ginger", "", "ST300"},
		{"27.0.6.46330.5043500", "", "ST10,WLA"},           // unstamped
		{"27.0.6.46330.5043500@sm2/burns", "", "ST10,WLA"}, // only a preview board
		{"27.0.6.46330.5043500@sm2/lisa", "", "ST10,WLA"},  // only a preview board
		{"27.0.6.46330.5043500@sm2/foo", "", "ST10,WLA"},   // only boards the table does not know
		{generic, "spotty3", "ST10,WLA"},                   // a preview board: its own package's size decides
	} {
		pkg := &stu.Package{
			Size: 0, Target: "", Targets: []string{"st10", "wla"}, Mainline: false, KernelTarget: "", Native: false,
			Modules: []stu.Module{{
				Name: "ubi.img", Size: 86114304, Target: "", Targets: []string{"st10", "wla"}, Native: false,
				Boards: stu.BoardsStamped(test.stamp),
			}},
		}

		if got := strings.Join(install.StockModels(pkg, test.board), ","); got != test.want {
			t.Errorf("StockModels(%s, board %q) = %s, want %s", test.stamp, test.board, got, test.want)
		}
	}
}
