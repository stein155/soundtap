// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package stu_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/install"
	"github.com/stein155/soundtap/app/internal/modeltable"
	"github.com/stein155/soundtap/app/internal/stu"
)

// The install probe's models (install.StockModels) agree with the install itself
// (install.BoardRefusal) on Bose's real packages, with their real ubi.img sizes and stamps, on
// every board of the model table: on a board, its model is listed exactly when the board takes the
// package. On a preview board with a package of its own that is the size of that package
// (rhino.sm2 on a Series III board reads WLA alone).
func TestStockModelsAgreeWithBoardRefusal(t *testing.T) {
	t.Parallel()

	for _, pkg := range stu.BosePackages(t) {
		names := make([]string, len(pkg.Modules))
		ubi := stu.Module{Name: "", Size: 0, Target: "", Targets: nil, Native: false, Boards: 0}

		for i, module := range pkg.Modules {
			names[i] = module.Name
			if module.Name == "ubi.img" {
				ubi.Size, ubi.Boards = module.Size, stu.BoardsStamped(module.Stamp)
			}
		}

		for _, variant := range modeltable.Variants {
			scanned, err := stu.ScanChain(t, names, variant.Name)
			if err != nil {
				continue // not a chain this board scans at all
			}

			for i := range scanned.Modules {
				if scanned.Modules[i].Name == "ubi.img" {
					scanned.Modules[i].Size, scanned.Modules[i].Boards = ubi.Size, ubi.Boards
					ubi = scanned.Modules[i]
				}
			}

			taken := install.BoardRefusal(variant.Model, variant.Name, ubi) == nil
			models := install.StockModels(scanned, variant.Name)
			listed := slices.Contains(models, strings.ToUpper(variant.Model))

			if taken != listed {
				t.Errorf("Bose's %s on %s: taken %v, models %v", pkg.Name, variant.Name, taken, models)
			}
		}
	}
}

// Without a speaker's board, the models are the stamp's: the tested boards' it names, else its
// preview boards', and none for boards the model table does not know.
func TestStockModelsFollowTheStamp(t *testing.T) {
	t.Parallel()

	want := map[string]string{
		"sm2": "WLA", "scm": "ST20", "rhino.sm2": "ST10", "lisa.sm2": "ST10",
		"lisa.scm": "ST20", "ginger.sm2": "ST300",
	}

	for _, pkg := range stu.BosePackages(t) {
		if want[pkg.Name] == "" {
			continue
		}

		names := make([]string, len(pkg.Modules))
		for i, module := range pkg.Modules {
			names[i] = module.Name
		}

		scanned, err := stu.ScanChain(t, names, "")
		if err != nil {
			t.Fatalf("%s: %v", pkg.Name, err)
		}

		for i := range scanned.Modules {
			if scanned.Modules[i].Name == "ubi.img" {
				for _, module := range pkg.Modules {
					if module.Name == "ubi.img" {
						scanned.Modules[i].Boards = stu.BoardsStamped(module.Stamp)
					}
				}
			}
		}

		if got := strings.Join(install.StockModels(scanned, ""), ","); got != want[pkg.Name] {
			t.Errorf("StockModels(Bose's %s) = %s, want %s", pkg.Name, got, want[pkg.Name])
		}

		rootfs := slices.IndexFunc(scanned.Modules, func(m stu.Module) bool { return m.Name == "ubi.img" })
		scanned.Modules[rootfs].Boards = stu.BoardsStamped("27.0.6.46330.5043500@sm2/foo")

		if got := install.StockModels(scanned, ""); len(got) != 0 {
			t.Errorf("StockModels(Bose's %s stamped for an unknown board) = %v, want none", pkg.Name, got)
		}
	}
}
