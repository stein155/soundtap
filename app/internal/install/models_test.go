// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package install_test

import (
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
		}

		err := install.BoardRefusal(test.model, test.board, module)
		if (err != nil) != test.refused {
			t.Errorf("install.BoardRefusal(%s, %q, %d bytes) = %v, want refused %v",
				test.model, test.board, test.size, err, test.refused)
		}
	}

	for size, refused := range map[int64]bool{86114304: false, 86114305: true, 89653248: true} {
		native := stu.Module{
			Name: "soundtap-rootfs", Size: size, Target: "st10", Targets: []string{"st10"}, Native: true,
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
