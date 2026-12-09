// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package install holds what an STU install decides and writes outside the HTTP
// handler: which model this speaker is and what a package may do to it, the boot chain
// checks and NAND writes for mtd0-mtd4, the staging helpers and the install record
// support reads after the reboot. internal/web streams the upload and calls these.
package install

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/modeltable"
	"github.com/stein155/soundtap/app/internal/stu"
)

// modelWLA is the Wireless Link's model name.
const modelWLA = "wla"

// modUBI is the name of Bose's rootfs module.
const modUBI = "ubi.img"

// PackageModule finds a module the way this speaker would take it: by its name with the
// model suffix stripped, and only when the suffix is this speaker's own or absent. A
// universal package calls the shared SPL soundtap-spl.binky, a name frozen for alpha.12 and
// older; the bare soundtap-spl is taken too.
func PackageModule(pkg *stu.Package, name, model string) (stu.Module, bool) {
	return moduleWithSuffix(pkg, name, VariantForModel(model))
}

// moduleWithSuffix finds the module called name that a speaker taking suffix takes: the
// unsuffixed one or the one carrying that suffix.
func moduleWithSuffix(pkg *stu.Package, name, suffix string) (stu.Module, bool) {
	for _, module := range pkg.Modules {
		if base, mine := stu.ModuleForModel(module.Name, suffix); mine && base == name {
			return module, true
		}
	}

	return noModule(), false
}

// noModule is the zero module a failed lookup returns.
func noModule() stu.Module {
	return stu.Module{Name: "", Size: 0, Target: "", Targets: nil, Native: false, Boards: 0}
}

// ErrAnotherBoardsPackage refuses Bose's rootfs stamped for other boards than this one. The
// install answers it with its text: it says whose package it is and what this speaker is.
var ErrAnotherBoardsPackage = errors.New("this is Bose's package for")

// The refusals of a package or a model. A message with values reads them around its
// sentinel, as it always has.
var (
	errNotSupported     = errors.New("firmware installation is not supported on")
	errCannotInstall    = errors.New("firmware cannot be installed on")
	errLargerThanBose   = errors.New("larger than any")
	errNotBoardsPackage = errors.New("not the size of Bose's 27.0.6 package for the")
	errNoRootfs         = errors.New("package has no rootfs module")
	errKernelCannot     = errors.New("kernel cannot be installed on")
	errHalfChain        = errors.New("package must carry SPL and U-Boot: a half-restored boot chain has no way back")
	errUnknownVariant   = errors.New("unknown immutable hardware variant")
	errNoOneModel       = errors.New("cannot establish one immutable hardware model for firmware install")
)

// SuffixedKernelModels lists the speakers a universal package carries a kernel for: every
// model whose modules carry that kernel's suffix, so the ST300 with the Wireless Link's.
func SuffixedKernelModels(pkg *stu.Package) []string {
	var models []string

	for _, m := range pkg.Modules {
		if stu.BaseModuleName(m.Name) != "soundtap-kernel" || m.Name == "soundtap-kernel" {
			continue
		}

		suffix := m.Name[strings.LastIndex(m.Name, ".")+1:]
		for _, model := range modeltable.Models {
			if model.ModuleSuffix == suffix {
				models = append(models, strings.ToUpper(model.Name))
			}
		}
	}

	return models
}

// StockModels names the models Bose's package is for, as the install probe reports them, out of
// those whose chain it matches (pkg.Targets). A ubi.img stamped for boards (stu.BoardsStamped) is
// for the models of the tested boards it names, as boardStamp holds it: the ST10's rhino.sm2
// reads ST10 and the generic sm2 package WLA, although both match the shared eight-module chain
// under both ceilings. A stamp naming only preview boards (lisa.sm2, burns.sm2) is for their
// models, and one naming only boards the model table does not know is for none. An unstamped
// ubi.img keeps the chain's answer, and so does a preview board with a Bose package of its own
// (stu.BoardRootfs), which BoardRefusal decides by that package's size before the stamp. Last,
// this speaker's own model is listed exactly when BoardRefusal takes the package on board, so the
// field never says a package is for this speaker while the install refuses it, or the reverse.
func StockModels(pkg *stu.Package, board string) []string {
	targets := make([]string, 0, len(pkg.Targets))
	for _, target := range pkg.Targets {
		targets = append(targets, strings.ToUpper(target))
	}

	ubi, found := pkg.Module(modUBI)
	if !found {
		return targets
	}

	models := targets

	if ubi.Boards.Stamped() && stu.BoardRootfs(board) == 0 {
		models = stampedModels(ubi.Boards, targets)
	}

	live := ModelForVariant(board)
	if own := strings.ToUpper(live); live != "" && slices.Contains(targets, own) {
		taken, listed := BoardRefusal(live, board, ubi) == nil, slices.Contains(models, own)
		if taken && !listed {
			models = append(slices.Clone(models), own)
		}

		if !taken && listed {
			models = slices.DeleteFunc(slices.Clone(models), func(m string) bool { return m == own })
		}
	}

	return models
}

// stampedModels is the models of the tested boards in boards, else of its preview boards, out
// of targets: none for a stamp naming only boards the model table does not know.
func stampedModels(boards stu.BoardSet, targets []string) []string {
	tested, preview := []string{}, []string{}

	for _, name := range boards.Names() {
		variant, _ := modeltable.VariantNamed(name)
		model, list := strings.ToUpper(variant.Model), &tested

		if variant.Preview {
			list = &preview
		}

		if slices.Contains(targets, model) && !slices.Contains(*list, model) {
			*list = append(*list, model)
		}
	}

	if len(tested) == 0 {
		return preview
	}

	return tested
}

// BootloaderModules names the SPL and U-Boot modules in whichever chain this
// package uses: SoundTap's own universal chain, or the stock BOSE one it goes back to.
// The model table (os/models.json) says whose chain each model takes: the ST10 and the ST300
// take the Wireless Link's whole sm2 chain and the ST20 its U-Boot, so they look those
// modules up by that suffix. The ST20 takes soundtap-spl.spotty, which holds the same SPL as
// soundtap-spl.binky: one SPL boots every model, and the name stays for older soundtapd.
func BootloaderModules(pkg *stu.Package, model string) (stu.Module, stu.Module, bool) {
	entry, _ := modeltable.ModelNamed(model)
	for _, names := range [][2]string{{"soundtap-spl", "soundtap-uboot"}, {"MLO", "u-boot.img"}} {
		spl, found := moduleWithSuffix(pkg, names[0], entry.SPL)
		if !found {
			continue
		}

		uboot, found := moduleWithSuffix(pkg, names[1], entry.UBoot)
		if found {
			return spl, uboot, true
		}
	}

	return noModule(), noModule(), false
}

// KnownModel refuses every model an install is not proven on: any the model table does not
// name.
func KnownModel(variant string) error {
	if _, ok := modeltable.ModelNamed(variant); !ok {
		return fmt.Errorf("%w %s", errNotSupported, variant)
	}

	return nil
}

// ModelRefusal judges one module against the hardware it would be written to.
// No model keeps Bose's updater once it runs our boot chain, so refusing a stock
// package here would leave a speaker that can be flashed to SoundTap but never back.
// What keeps an install safe is that flash.Plan writes only the slot the speaker is
// not running from, and refuses outright when it cannot tell which that is.
func ModelRefusal(variant string, module stu.Module) error {
	return BoardRefusal(variant, LiveBoard(), module)
}

// BoardRefusal is ModelRefusal for a speaker on board: a preview board with a Bose package of
// its own (stu.BoardRootfs) takes Bose's ubi.img at exactly that package's size. Our own
// rootfs is held to the model's ceiling on every board.
func BoardRefusal(variant, board string, module stu.Module) error {
	err := KnownModel(variant)
	if err != nil {
		return err
	}
	// Bose's ST300 package also carries STP_Update and the .bos for the soundbar
	// processor. This installer writes only SPL, U-Boot, kernel and rootfs by name and
	// skips the rest, so going back to Bose leaves the processor as it is, as SoundTap
	// itself does.
	if !module.Installable(variant) {
		target := module.Target
		if target == "" && len(module.Targets) > 0 {
			target = strings.Join(module.Targets, "/")
		}

		return fmt.Errorf("%s %w %s", target, errCannotInstall, variant)
	}
	// A rootfs bigger than anything Bose has streamed to this exact model is not
	// something the timed installer has ever been shown to survive.
	if own := stu.BoardRootfs(board); own != 0 && ModelForVariant(board) == variant && module.Name == modUBI {
		if module.Size != own {
			return fmt.Errorf("ubi.img is %d bytes, %w %s (%d bytes)", module.Size, errNotBoardsPackage, board, own)
		}

		return nil
	}

	err = boardStamp(variant, board, module)
	if err != nil {
		return err
	}

	if (module.Name == modUBI || module.Name == "soundtap-rootfs") && module.Size > stu.RootfsLimit(variant) {
		return fmt.Errorf("ubi.img is %d bytes, %w %s package Bose has streamed",
			module.Size, errLargerThanBose, variant)
	}

	return nil
}

// boardStamp refuses Bose's ubi.img when the boards Bose stamped it for do not include this
// one. The ST10 and the Wireless Link share one module chain, and the rootfs ceiling alone
// took the ST10's package on the Wireless Link (its ceiling is the larger); the stamp is what
// tells Bose's packages for them apart. A speaker that cannot name its board is taken to be
// its model's own. A stamp that names only boards the model table does not know is refused
// too (stu.BoardSet.Takes): such a package is for a board other than this one. Our
// soundtap-rootfs carries the generic sm2 stamp for stock's sake and is not held to it; an
// ubi.img without a stamp is held to the ceiling alone, as before.
//
// A preview board with a Bose package of its own (stu.BoardRootfs) never gets here: BoardRefusal
// takes Bose's ubi.img of exactly that size first, as it did before the stamp was read. That
// is a choice, not an oversight: the stamp agrees with the size for spotty3, mojo3, lisa2 and
// lisa, and only the SA-5 (burns) differs, which keeps taking the generic sm2 package (same
// size as its own, with the same root file system for it) although the generic stamp does not
// name it and U-Boot's USB recovery refuses that pairing. Changing a preview board's way back
// waits for one on hardware.
func boardStamp(variant, board string, module stu.Module) error {
	if module.Name != modUBI {
		return nil
	}

	if board == "" {
		model, _ := modeltable.ModelNamed(variant)
		board = model.Variant
	}

	if module.Boards.Takes(board) {
		return nil
	}

	own, _ := modeltable.VariantNamed(board)

	names := module.Boards.Names()
	if len(names) == 0 {
		return fmt.Errorf("%w boards SoundTap does not know, and this speaker is a %s (%s): "+
			"it takes Bose's package for its own model", ErrAnotherBoardsPackage, own.Product, board)
	}

	products := make([]string, 0, len(names))

	for _, name := range names {
		v, _ := modeltable.VariantNamed(name)
		if !slices.Contains(products, v.Product) {
			products = append(products, v.Product)
		}
	}

	return fmt.Errorf("%w the %s (%s), and this speaker is a %s (%s): it takes Bose's package for its own model",
		ErrAnotherBoardsPackage, strings.Join(products, ", "), strings.Join(names, ", "), own.Product, board)
}

// PackageRefusal judges a whole package against the hardware variant.
func PackageRefusal(variant string, pkg *stu.Package) error {
	ubi, found := pkg.Module(modUBI)
	if !found {
		ubi, found = pkg.Module("soundtap-rootfs")
	}

	if !found {
		return errNoRootfs
	}

	err := ModelRefusal(variant, ubi)
	if err != nil {
		return err
	}
	// One kernel serves every model in a universal package, so the name inside it names
	// whichever model the build was driven from. A kernel module suffixed for this
	// speaker is the package saying it is for this speaker; the install path already
	// trusts that suffix (kernelWasSuffixed), and this gate refused what it would take.
	if _, suffixed := pkg.Module("soundtap-kernel." + VariantForModel(variant)); pkg.Mainline &&
		pkg.KernelTarget != variant && !suffixed {
		return fmt.Errorf("%s %w %s", pkg.KernelTarget, errKernelCannot, variant)
	}
	// Going back to stock is a supported install on every model: all three run our own
	// boot chain, so none has Bose's updater left to do it (ADR 0009), and this endpoint
	// is the way back. The package has to carry the whole boot chain, though. Writing
	// only kernel and rootfs leaves a board running our SPL against Bose's kernel.
	// A Wireless Link package needs it in either direction: its SoundTap packages carry
	// the chain too, and nothing else on it can bring one.
	if !pkg.Mainline || variant == "wla" {
		_, _, found = BootloaderModules(pkg, variant)
		if !found {
			return fmt.Errorf("a %s %w", strings.ToUpper(variant), errHalfChain)
		}
	}

	return nil
}

// LiveModel reads this speaker's model from /proc/variant and the kernel command line.
func LiveModel() (string, error) {
	return ModelFromVariants(LiveVariants()...)
}

// LiveVariants is this speaker's immutable hardware identity: /proc/variant and
// every variant= on the kernel command line. Empty off a speaker.
func LiveVariants() []string {
	variants := []string{}

	value, err := os.ReadFile("/proc/variant")
	if err == nil {
		if variant := strings.TrimSpace(string(value)); variant != "" {
			variants = append(variants, variant)
		}
	}

	value, err = os.ReadFile("/proc/cmdline")
	if err == nil {
		for field := range strings.FieldsSeq(string(value)) {
			if variant, ok := strings.CutPrefix(field, "variant="); ok {
				variants = append(variants, variant)
			}
		}
	}

	return variants
}

// LiveBoard is the one board every source of LiveVariants names, and empty when they name
// none or disagree: a preview board's own package size is taken only for a board they agree on.
func LiveBoard() string {
	return BoardFromVariants(LiveVariants()...)
}

// BoardFromVariants is the variant the given names agree on, as the model table spells it.
func BoardFromVariants(variants ...string) string {
	board := ""

	for _, variant := range variants {
		name := strings.ToLower(strings.TrimSpace(variant))
		if _, known := modeltable.VariantNamed(name); !known || (board != "" && name != board) {
			return ""
		}

		board = name
	}

	return board
}

// ModelFromVariants accepts the variants only when they all name one known model.
func ModelFromVariants(variants ...string) (string, error) {
	models := map[string]bool{}

	for _, variant := range variants {
		model := ModelForVariant(variant)
		if model == "" {
			return "", fmt.Errorf("%w %q", errUnknownVariant, variant)
		}

		models[model] = true
	}

	if len(models) != 1 {
		return "", errNoOneModel
	}

	for model := range models {
		return model, nil
	}

	panic("unreachable")
}

// VariantForModel is the suffix a package's modules use for this model (the model table's
// module_suffix). The ST300's module is the Wireless Link's: it takes binky's kernel and
// boot chain, with its own device tree from the rootfs (installer.c's ginger).
func VariantForModel(model string) string {
	m, _ := modeltable.ModelNamed(model)

	return m.ModuleSuffix
}

// BootVariant names the boot recipes for model: this speaker's own variant when it is that
// model and has recipes of its own (mojo and the Series III share another model's modules
// but boot their own device tree and codec script), otherwise the model's.
func BootVariant(model string) string {
	for _, v := range LiveVariants() {
		if ModelForVariant(v) == model {
			_, err := flash.MainlineRecipes(v)
			if err == nil {
				return v
			}
		}
	}
	// The model's own variant. The ST300's modules are the Wireless Link's; its device
	// tree (ginger) is not.
	m, _ := modeltable.ModelNamed(model)

	return m.Variant
}

// ModelForVariant maps a hardware variant (rhino, spotty, binky, ...) to its model name, as
// the model table (os/models.json) has it: the ST20 and ST30 Series III (spotty3, mojo3) run
// as the ST10, whose module they carry, and the SoundTouch 30 Series I (mojo) and stock's
// lisa as the ST20. "" for a variant the table does not name.
func ModelForVariant(variant string) string {
	v, _ := modeltable.VariantNamed(strings.ToLower(strings.TrimSpace(variant)))

	return v.Model
}
