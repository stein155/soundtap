// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/flash"
	"github.com/stein155/soundtap/app/internal/install"
	"github.com/stein155/soundtap/app/internal/ubootenv"
	"github.com/stein155/soundtap/app/internal/ubootenv/ubootenvtest"
)

var (
	// errPowerCut is every NAND command from the moment the power goes.
	errPowerCut = errors.New("the power went")
	// errNoBoot is a board that does not boot, as boot finds it.
	errNoBoot = errors.New("does not boot")
)

// wayBackBoard is a Wireless Link running SoundTap from PONG on our boot chain, with the
// environment our installs leave (our recipes, PONG selected, SoundTap's markers, the
// redundant format), and Bose's package for it.
type wayBackBoard struct {
	nand    *fakeFlash
	handler *Handler
	marker  string
	pkg     []byte
	// The images that tell whose chain each copy holds and whether PING has a whole kernel.
	boseSPL, boseUBoot, ourSPL, ourUBoot, kernel []byte
}

func newWayBackBoard(t *testing.T) *wayBackBoard {
	t.Helper()

	pkg := stockWLAPackage(t)
	mlo, uboot := scanBootChain(t, pkg, "MLO", "u-boot.img")
	kernel, _ := scanBootChain(t, pkg, "linuxPatched", "")

	board := &wayBackBoard{
		nand: newFakeFlash(), handler: nil, marker: filepath.Join(t.TempDir(), "run", "way-back"), pkg: pkg,
		boseSPL: mlo.Bytes(), boseUBoot: uboot.Bytes(),
		ourSPL: bytes.Repeat([]byte("our SPL "), 0x80), ourUBoot: bytes.Repeat([]byte("our U-Boot "), 0x60),
		kernel: kernel.Bytes(),
	}
	board.nand.writes = map[string][]byte{"/dev/mtd4": twoUBoots(board.ourUBoot)}

	for _, dev := range []string{"/dev/mtd0", "/dev/mtd1", "/dev/mtd2", "/dev/mtd3"} {
		board.nand.writes[dev] = append([]byte(nil), board.ourSPL...)
	}

	board.handler = board.restart(t)

	env := soundtapEnv(t)

	recipes, err := flash.MainlineRecipes("binky")
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range recipes {
		key, value, _ := strings.Cut(entry, "=")
		env.Set(key, value)
	}

	err = ubootenvtest.Image(board.nand.writes, "/dev/mtd5", "/dev/mtd4", env)
	if err != nil {
		t.Fatal(err)
	}

	return board
}

// restart is soundtapd started again within the same boot: our U-Boot's command line, which
// still says redundant, and the marker on /run.
func (b *wayBackBoard) restart(t *testing.T) *Handler {
	t.Helper()

	env := map[string][]byte{}
	for dev, data := range b.nand.writes {
		env[dev] = bytes.Clone(data)
	}

	handler := wlaInstallServer(t, b.nand, "root=ubi0:rootfs ubi.mtd=9,2048") // running PONG
	// wlaInstallServer seeds its own environment; the board keeps the one it has.
	b.nand.writes = env
	handler.wayBackPath = b.marker
	handler.bootGuardFn = func(_ uint32, settle func(fallback bool) error) error { return settle(false) }

	return handler
}

// holds reports whether dev holds image whole at off.
func holds(dev []byte, off int, image []byte) bool {
	return len(dev) >= off+len(image) && bytes.Equal(dev[off:off+len(image)], image)
}

// whose names the chain whose image dev holds at off: "bose", "ours" or "" (neither whole).
func whose(dev []byte, off int, bose, ours []byte) string {
	switch {
	case holds(dev, off, bose):
		return "bose"
	case holds(dev, off, ours):
		return "ours"
	default:
		return ""
	}
}

// boot is what the board does from the NAND as it is: the slot it boots and on whose
// U-Boot, or why it does not boot.
//
// The ROM boots the first whole SPL copy, mtd0 to mtd3. Bose's SPL boots only the first
// U-Boot copy; ours the first copy when it is ours, else the spare when that is ours. Our
// U-Boot reads a redundant copy that checks out and the single copy otherwise; Bose's only
// the single copy. A recipe with nboot.e runs only on Bose's U-Boot; ours on either. PING,
// the slot the way back writes, boots once its kernel partition holds Bose's kernel whole
// and its rootfs was written; PONG, SoundTap's, only through our recipes.
func (b *wayBackBoard) boot() (string, string, error) {
	writes := b.nand.writes

	spl := ""

	for _, dev := range []string{"/dev/mtd0", "/dev/mtd1", "/dev/mtd2", "/dev/mtd3"} {
		if spl = whose(writes[dev], 0, b.boseSPL, b.ourSPL); spl != "" {
			break
		}
	}

	first := whose(writes["/dev/mtd4"], 0, b.boseUBoot, b.ourUBoot)
	spare := whose(writes["/dev/mtd4"], install.SecondUBootOffset, b.boseUBoot, b.ourUBoot)

	var uboot string

	switch {
	case spl == "bose" && first == "bose":
		uboot = "bose"
	case spl == "ours" && (first == "ours" || spare == "ours"):
		uboot = "ours"
	default:
		return "", "", fmt.Errorf("%w: SPL %q finds no U-Boot it boots (first copy %q, spare %q)",
			errNoBoot, spl, first, spare)
	}

	var (
		env *ubootenv.Env
		err error
	)

	if uboot == "ours" {
		env, err = ubootenvtest.Load(writes, "/dev/mtd5", "/dev/mtd4")
	} else {
		single := append(bytes.Clone(writes["/dev/mtd5"]), bytes.Repeat([]byte{0xff}, ubootenv.LegacySize)...)
		env, err = ubootenv.ParseLegacy(single[:ubootenv.LegacySize])
	}

	if err != nil {
		return "", uboot, fmt.Errorf("%s U-Boot boots its built-in environment: %w", uboot, err)
	}

	slot := flash.SelectedSlot(env)
	key := map[string]string{"PING": "nand_boot", "PONG": "nand_boot2"}[slot]
	recipe, _ := env.Get(key)
	_, ourRecipes := env.Get("slot_boot")

	switch {
	case key == "":
		return "", uboot, fmt.Errorf("%w: bootcmd selects no slot", errNoBoot)
	case strings.Contains(recipe, "nboot.e") && uboot != "bose":
		return slot, uboot, fmt.Errorf("%w: our U-Boot cannot run Bose's %s", errNoBoot, key)
	case strings.Contains(recipe, "nboot.e") && slot == "PONG":
		return slot, uboot, fmt.Errorf("%w: Bose's recipe boots SoundTap's slot", errNoBoot)
	case !strings.Contains(recipe, "nboot.e") && (!strings.Contains(recipe, "run slot_boot") || !ourRecipes):
		return slot, uboot, fmt.Errorf("%w: %s = %q runs nothing", errNoBoot, key, recipe)
	case slot == "PING" && !holds(writes["/dev/mtd6"], 0, b.kernel):
		return slot, uboot, fmt.Errorf("%w: PING is selected without its whole kernel", errNoBoot)
	case slot == "PING" && b.nand.ubi["/dev/mtd8"] == nil:
		return slot, uboot, fmt.Errorf("%w: PING is selected without its root filesystem", errNoBoot)
	}

	return slot, uboot, nil
}

// boseBack reports whether the board is back on stock as a whole: Bose's chain in every copy
// and Bose's environment byte for byte, selecting PING.
func (b *wayBackBoard) boseBack(t *testing.T) {
	t.Helper()

	for _, dev := range []string{"/dev/mtd0", "/dev/mtd1", "/dev/mtd2", "/dev/mtd3"} {
		if !holds(b.nand.writes[dev], 0, b.boseSPL) {
			t.Errorf("%s does not hold Bose's SPL", dev)
		}
	}

	if !holdsTwoUBoots(b.nand.writes["/dev/mtd4"], b.boseUBoot) {
		t.Error("mtd4 does not hold Bose's U-Boot twice")
	}

	single := b.nand.writes["/dev/mtd5"]
	if len(single) < ubootenv.LegacySize || !bytes.Equal(single[:ubootenv.LegacySize], factoryEnvImage(t)) {
		t.Error("the environment is not Bose's single copy, byte for byte")
	}

	redundant := b.nand.writes["/dev/mtd4"][ubootenv.RedundantOffset:]
	if !bytes.Equal(redundant, bytes.Repeat([]byte{0xff}, len(redundant))) {
		t.Error("a redundant environment copy is left for a U-Boot of ours to prefer")
	}

	slot, uboot, err := b.boot()
	if err != nil || slot != "PING" || uboot != "bose" {
		t.Errorf("boots %s on %s U-Boot (%v), want PING on Bose's", slot, uboot, err)
	}
}

// The way back runs in the USB stick's order: Bose's kernel, then the selection under our
// recipes, then the single copy, then Bose's chain, then Bose's recipes.
func TestWayBackSelectsBoseSlotBeforeItsBootChain(t *testing.T) {
	t.Parallel()

	board := newWayBackBoard(t)

	rec := installStock(t, board.handler, board.pkg)
	if rec.Code != http.StatusOK {
		t.Fatalf("way back = %d %s", rec.Code, rec.Body)
	}

	board.boseBack(t)

	indexOf := func(want string) int {
		for index, cmd := range board.nand.cmds {
			if strings.HasPrefix(cmd, want) {
				return index
			}
		}

		t.Fatalf("no %q in %q", want, board.nand.cmds)

		return -1
	}

	kernel := indexOf("nandwrite -p /dev/mtd6")
	single := indexOf("nandwrite -p /dev/mtd5")
	chain := indexOf("flash_erase /dev/mtd4 0 8")

	selected := -1

	for index, cmd := range board.nand.cmds {
		if strings.HasPrefix(cmd, "fw_setenv") && selected < 0 && index > kernel {
			selected = index
		}
	}

	if kernel >= selected || selected >= single || single >= chain {
		t.Errorf("kernel %d, selection %d, single copy %d, Bose's chain %d: want that order\n%s",
			kernel, selected, single, chain, strings.Join(board.nand.cmds, "\n"))
	}
}

// A power cut at any step of the way back leaves a board that boots: SoundTap's slot until
// Bose's is selected, Bose's from then on, each under a U-Boot that reads the environment in
// the format it was written in and runs its recipes.
func TestWayBackPowerCutAtEveryStep(t *testing.T) {
	t.Parallel()

	full := newWayBackBoard(t)

	rec := installStock(t, full.handler, full.pkg)
	if rec.Code != http.StatusOK {
		t.Fatalf("way back = %d %s", rec.Code, rec.Body)
	}

	for cut := range full.nand.cmds {
		board := newWayBackBoard(t)
		calls := 0
		board.handler.flashRunner = func(stdin io.Reader, name string, args ...string) error {
			calls++
			if calls > cut {
				return errPowerCut
			}

			return board.nand.run(stdin, name, args...)
		}

		if rec := installStock(t, board.handler, board.pkg); rec.Code == http.StatusOK {
			t.Fatalf("cut before %q: the install reported success", full.nand.cmds[cut])
		}

		slot, uboot, err := board.boot()
		if err != nil {
			t.Errorf("cut before %q: %v", full.nand.cmds[cut], err)

			continue
		}

		for _, cmd := range board.nand.cmds {
			if strings.Contains(cmd, "/dev/mtd7") || strings.Contains(cmd, "/dev/mtd9") {
				t.Errorf("cut before %q: the running slot was written: %s", full.nand.cmds[cut], cmd)
			}
		}

		t.Logf("cut before %-60.60q boots %s on %s U-Boot", full.nand.cmds[cut], slot, uboot)
	}
}

// Sent again in the same boot after it failed with Bose's chain on NAND, Bose's file goes
// through with every environment write in the single copy Bose's U-Boot reads, from this
// soundtapd or one restarted since: the command line of our U-Boot, which booted this
// system, still says redundant.
func TestWayBackRetriedInTheSameBootKeepsBoseFormat(t *testing.T) {
	t.Parallel()

	for _, restarted := range []bool{false, true} {
		board := newWayBackBoard(t)
		// Bose's recipes do not go in: the failure after Bose's chain was written.
		board.handler.flashRunner = func(stdin io.Reader, name string, args ...string) error {
			if name == "fw_setenv" {
				script, _ := os.ReadFile(args[len(args)-1])
				if bytes.Contains(script, []byte("nboot.e")) {
					return errInjected
				}
			}

			return board.nand.run(stdin, name, args...)
		}

		if rec := installStock(t, board.handler, board.pkg); rec.Code == http.StatusOK {
			t.Fatal("the first attempt was meant to fail at Bose's recipes")
		}

		slot, uboot, err := board.boot()
		if err != nil || uboot != "bose" {
			t.Fatalf("after the failed attempt: %s on %s U-Boot, %v", slot, uboot, err)
		}

		handler := board.handler
		if restarted {
			handler = board.restart(t)
		}

		handler.flashRunner = func(stdin io.Reader, name string, args ...string) error {
			err := board.nand.run(stdin, name, args...)

			_, _, bootErr := board.boot()
			if bootErr != nil {
				t.Errorf("restarted %v, after %s %s: %v", restarted, name, strings.Join(args, " "), bootErr)
			}

			if name == "nandwrite" && flagValue(args, "-s") == ubootenv.RedundantOffset {
				t.Errorf("restarted %v: a redundant environment copy was written under Bose's U-Boot: %s",
					restarted, args)
			}

			return err
		}

		if rec := installStock(t, handler, board.pkg); rec.Code != http.StatusOK {
			t.Fatalf("restarted %v: the retry = %d %s", restarted, rec.Code, rec.Body)
		}

		board.boseBack(t)
	}
}

// The boot confirm after the way back, from this soundtapd or one restarted in the same boot,
// leaves Bose's single copy as it is: converted to the redundant format our U-Boot's command
// line asks for, Bose's U-Boot would boot its built-in environment.
func TestBootConfirmAfterTheWayBackKeepsBoseFormat(t *testing.T) {
	t.Parallel()

	board := newWayBackBoard(t)

	if rec := installStock(t, board.handler, board.pkg); rec.Code != http.StatusOK {
		t.Fatalf("way back = %d %s", rec.Code, rec.Body)
	}

	for name, handler := range map[string]*Handler{"same": board.handler, "restarted": board.restart(t)} {
		before := len(board.nand.cmds)

		err := handler.ConfirmBoot()
		if err != nil {
			t.Fatalf("%s soundtapd: confirm: %v", name, err)
		}

		if wrote := board.nand.cmds[before:]; len(wrote) > 0 {
			t.Errorf("%s soundtapd: the confirm wrote %q", name, wrote)
		}

		board.boseBack(t)
	}
}

// Once Bose's software is installed and selected, no install runs before the restart, from
// this soundtapd or a restarted one: each would hold SoundTap's slot under Bose's recipes
// while it rewrote the other.
func TestNoInstallAfterTheWayBackUntilRestart(t *testing.T) {
	t.Parallel()

	board := newWayBackBoard(t)

	if rec := installStock(t, board.handler, board.pkg); rec.Code != http.StatusOK {
		t.Fatalf("way back = %d %s", rec.Code, rec.Body)
	}

	for name, handler := range map[string]*Handler{"same": board.handler, "restarted": board.restart(t)} {
		before := len(board.nand.cmds)

		for _, body := range [][]byte{board.pkg, universalST10Package(t)} {
			rec := installStock(t, handler, body)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "restart") {
				t.Errorf("%s soundtapd: install = %d %s, want a refusal until the restart", name, rec.Code, rec.Body)
			}
		}

		if len(board.nand.cmds) != before {
			t.Errorf("%s soundtapd: the refused install ran %q", name, board.nand.cmds[before:])
		}

		var rep Report

		rec := postUnsigned(t, handler, board.pkg, checkPath, "")

		err := json.NewDecoder(rec.Body).Decode(&rep)
		if err != nil || rep.Installable {
			t.Errorf("%s soundtapd: check says installable (%v): %+v", name, err, rep)
		}
	}

	board.boseBack(t)
}

// What a restart forgets: a marker that names no state, or none, leaves the plan as the
// command line says.
func TestWayBackMarkerOnlyLowersTheFormat(t *testing.T) {
	t.Parallel()

	board := newWayBackBoard(t)

	for _, tcase := range []struct {
		content   string
		redundant bool
	}{{"", true}, {"junk\n", true}, {"legacy-env\n", false}, {"bose\n", false}} {
		content, redundant := tcase.content, tcase.redundant

		err := os.MkdirAll(filepath.Dir(board.marker), 0o755)
		if err == nil {
			err = os.WriteFile(board.marker, []byte(content), 0o600)
		}

		if err != nil {
			t.Fatal(err)
		}

		target, err := board.restart(t).plan()
		if err != nil || target.EnvRedundant != redundant {
			t.Errorf("marker %q: redundant %v (%v), want %v", content, target.EnvRedundant, err, redundant)
		}
	}
}
