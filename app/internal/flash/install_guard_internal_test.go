// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/ubootenv"
	"github.com/stein155/soundtap/app/internal/ubootenv/ubootenvtest"
)

// envNAND is the environment's two blocks, mtd5 and the last of mtd4, holding our
// redundant environment: what fw_setenv put there, what fw_printenv reads back.
type envNAND struct {
	nand   map[string][]byte
	writes int
}

// errEnvWriteFailed is the save failure the boot guard tests inject.
var errEnvWriteFailed = errors.New("env write failed")

func newEnvNAND(t *testing.T, edit func(*ubootenv.Env)) *envNAND {
	t.Helper()
	env := factoryEnv(t)
	edit(env)

	fake := &envNAND{nand: map[string][]byte{}, writes: 0}

	err := ubootenvtest.Image(fake.nand, "/dev/mtd5", "/dev/mtd4", env)
	if err != nil {
		t.Fatal(err)
	}

	return fake
}

func (n *envNAND) installer(running, alt Slot) *Installer {
	return &Installer{
		Target: Target{
			Running: running, Alternate: alt, EnvMTD: 5, EnvSize: 0x20000, EnvEraseSize: 0x20000,
			EnvRedundant: true, BootloaderSizes: map[int]int64{4: 0x1e0000},
			BootloaderEraseSizes: map[int]int64{4: 0x20000}, PersistentName: "",
			BootCount: false,
		},
		Open: nil, written: nil,
		Run: func(_ io.Reader, name string, args ...string) error {
			if name == "fw_setenv" {
				err := ubootenvtest.SetEnv(n.nand, args)
				if err != nil {
					return fmt.Errorf("fw_setenv: %w", err)
				}

				n.writes++
			}

			return nil
		},
	}
}

func (n *envNAND) read(_ string, args ...string) ([]byte, error) {
	out, err := ubootenvtest.PrintEnv(n.nand, args)
	if err != nil {
		return nil, fmt.Errorf("fw_printenv: %w", err)
	}

	return out, nil
}

func (n *envNAND) env(t *testing.T) *ubootenv.Env {
	t.Helper()

	env, err := ubootenvtest.Load(n.nand, "/dev/mtd5", "/dev/mtd4")
	if err != nil {
		t.Fatal(err)
	}

	return env
}

// A first install selected PONG and was never rebooted into. A second one is about to
// erase PONG again: the environment must boot PING, the running slot, before it does.
func TestHoldRunningSlotUndoesAnUnbootedSelection(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(env *ubootenv.Env) {
		err := SelectSlot(env, pong, SoundTapMarkers(""))
		if err != nil {
			t.Fatal(err)
		}
	})

	flasher := nand.installer(ping, pong)

	err := flasher.HoldRunningSlot(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)
	if got := SelectedSlot(env); got != "PING" {
		t.Fatalf("selected %q after the hold, want PING", got)
	}

	if got, _ := env.Get("bootcmd"); got != bootcmdPing {
		t.Errorf("bootcmd = %q", got)
	}
	// Already booting the running slot: no erase of the only copy.
	err = flasher.HoldRunningSlot(nand.read)
	if err != nil || nand.writes != 1 {
		t.Fatalf("second hold: err %v, %d writes, want 1", err, nand.writes)
	}
}

func TestSelectedSlotReadsBootcmd(t *testing.T) {
	t.Parallel()

	env := factoryEnv(t)
	env.Set("bootcmd", "run rt_boot")

	if got := SelectedSlot(env); got != "" {
		t.Fatalf("SelectedSlot = %q for a bootcmd naming neither slot", got)
	}

	env.Set("bootcmd", "run nand_boot2")

	if got := SelectedSlot(env); got != "PONG" {
		t.Fatalf("SelectedSlot without the ';' = %q, want PONG", got)
	}
}

// Bose's recipes run nboot.e, which our U-Boot does not have: replacing the chain must
// bring ours, and only once.
func TestInstallMainlineRecipesReplacesBoseRecipes(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(*ubootenv.Env) {})
	if boot, _ := nand.env(t).Get("nand_boot"); !strings.Contains(boot, "nboot.e") {
		t.Fatalf("factory nand_boot = %q, expected Bose's nboot.e recipe", boot)
	}

	flasher := nand.installer(ping, pong)

	err := flasher.InstallMainlineRecipes(nand.read, "rhino")
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)

	want, _ := MainlineRecipes("rhino")
	for _, entry := range want {
		key, value, _ := strings.Cut(entry, "=")
		if got, _ := env.Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}

	if args, _ := env.Get("soundtap_args"); !strings.Contains(args, "variant=rhino module_type=sm2") {
		t.Errorf("soundtap_args = %q", args)
	}

	err = flasher.InstallMainlineRecipes(nand.read, "rhino")
	if err != nil || nand.writes != 1 {
		t.Fatalf("reinstall: err %v, %d writes, want 1", err, nand.writes)
	}

	err = flasher.InstallMainlineRecipes(nand.read, "nobody")
	if err == nil {
		t.Fatal("an unknown variant got recipes")
	}
}

// Our U-Boot's console is UART0, where nobody is on any model (the ST300's soundbar
// processor, the ST10's and ST20's infrared receiver), so autoboot never waits for a key:
// every model with boot recipes gets bootdelay=-2 in place of the factory 1.
func TestInstallMainlineRecipesDropsTheBootDelayOnEveryModel(t *testing.T) {
	t.Parallel()

	models := recipeModels()
	for _, variant := range []string{"rhino", "spotty", "binky", "ginger"} {
		if _, ok := models[variant]; !ok {
			t.Fatalf("%s has no boot recipes", variant)
		}
	}

	for variant := range models {
		nand := newEnvNAND(t, func(env *ubootenv.Env) { env.Set("bootdelay", "1") })

		err := nand.installer(ping, pong).InstallMainlineRecipes(nand.read, variant)
		if err != nil {
			t.Fatal(variant, err)
		}

		if got, _ := nand.env(t).Get("bootdelay"); got != "-2" {
			t.Errorf("%s: bootdelay = %q, want -2", variant, got)
		}
	}
}

func TestInstallMainlineRecipesRefusesAForeignEnvironment(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(env *ubootenv.Env) { env.Delete("nand_boot2") })

	err := nand.installer(ping, pong).InstallMainlineRecipes(nand.read, "binky")
	if err == nil || nand.writes != 0 {
		t.Fatalf("err %v, %d writes; want a refusal and no write", err, nand.writes)
	}
}

// The way back to stock puts the stock recipes back as the factory fixture holds them and
// drops what only our U-Boot reads.
func TestInstallStockRecipesRestoresTheFactoryEntries(t *testing.T) {
	t.Parallel()

	factory := factoryEnv(t)

	nand := newEnvNAND(t, func(env *ubootenv.Env) {
		_, err := applyRecipes(env, mustRecipes(t, "binky"))
		if err != nil {
			t.Fatal(err)
		}
	})

	err := nand.installer(ping, pong).InstallStockRecipes(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)

	for _, key := range []string{"nand_boot", "nand_boot2"} {
		want, _ := factory.Get(key)
		if got, _ := env.Get(key); got != want {
			t.Errorf("%s = %q, want the factory %q", key, got, want)
		}
	}
	// The fixture's recipes are stockRecipes, so the two cannot drift apart.
	for _, entry := range stockRecipes() {
		key, value, _ := strings.Cut(entry, "=")
		if got, _ := factory.Get(key); got != value {
			t.Errorf("fixture %s = %q, want stockRecipes' %q", key, got, value)
		}
	}

	for _, key := range []string{"slot_boot", "soundtap_args", "stock_args", "mtdids", "mtdparts"} {
		if _, ok := env.Get(key); ok {
			t.Errorf("%s survived the way back to stock", key)
		}
	}

	if got, want := len(env.Keys()), len(factory.Keys()); got != want {
		t.Errorf("%d keys, want the factory's %d", got, want)
	}
}

// An environment RepairEnv rebuilt holds none of Bose's own entries. The way back puts them
// in and writes Bose's recipes all the same: Bose's U-Boot cannot boot its kernel with ours,
// as its fixsig reads only ${kloadaddr} (the WLA's boot loop of 2026-11-30). The result is
// the factory's boot path, run step by step as Bose's U-Boot runs it.
func TestInstallStockRecipesOverARebuiltEnvironment(t *testing.T) {
	t.Parallel()

	factory := factoryEnv(t)
	nand := newEnvNAND(t, func(*ubootenv.Env) {})
	inst := nand.installer(ping, pong)

	rebuilt, err := inst.rebuiltEnv("binky")
	if err != nil {
		t.Fatal(err)
	}

	err = ubootenvtest.Image(nand.nand, "/dev/mtd5", "/dev/mtd4", rebuilt)
	if err != nil {
		t.Fatal(err)
	}

	err = inst.InstallStockRecipes(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)

	for _, entry := range slices.Concat(stockDefaults(), stockRecipes(), []string{"bootdelay=1"}) {
		key, value, _ := strings.Cut(entry, "=")
		if got, _ := env.Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
		// The fixture's addresses and console are Bose's; the defaults cannot drift from them.
		if want, ok := factory.Get(key); ok && !strings.HasPrefix(key, "nand_args") && want != value {
			t.Errorf("factory %s = %q, stockDefaults has %q", key, want, value)
		}
	}

	for _, key := range []string{"slot_boot", "soundtap_args", "stock_args"} {
		if _, ok := env.Get(key); ok {
			t.Errorf("%s survived the way back to stock", key)
		}
	}

	env.Set("variant", "binky") // Bose's U-Boot sets these itself
	env.Set("module_type", "sm2")

	var steps []string

	runStockEntry(t, env, "nand_boot", func(cmd string) { steps = append(steps, cmd) })

	want := "echo Booting from nand ping...; mtdparts default; ubi part NAND.File-System-Ping 2048; ubifsmount ubi0; " +
		"ubifsload 0x82000000 /boot/binky_sm2.dtb; fdt addr 0x82000000; nboot.e 0x80007fc0 0 0x280000; " +
		"fixsig; bootm 0x80007fc0 - 0x82000000"
	if got := strings.Join(steps, "; "); got != want {
		t.Errorf("nand_boot runs\n  %s\nwant\n  %s", got, want)
	}

	if args, _ := env.Get("bootargs"); !strings.Contains(args, "console=ttyO3,115200n8 quiet") ||
		!strings.Contains(args, "ubi.mtd=8,2048") {
		t.Errorf("bootargs %q, want Bose's console and slot", args)
	}
}

// Our recipes hold autoboot with bootdelay=-2 on every model; the way back gives Bose's
// U-Boot the factory 1 again.
func TestInstallStockRecipesRestoresBootdelay(t *testing.T) {
	t.Parallel()

	for variant := range recipeModels() {
		nand := newEnvNAND(t, func(env *ubootenv.Env) { env.Set("bootdelay", "1") })
		inst := nand.installer(ping, pong)

		err := inst.InstallMainlineRecipes(nand.read, variant)
		if err != nil {
			t.Fatal(variant, err)
		}

		err = inst.InstallStockRecipes(nand.read)
		if err != nil {
			t.Fatal(variant, err)
		}

		if got, _ := nand.env(t).Get("bootdelay"); got != "1" {
			t.Errorf("%s: bootdelay = %q, want the factory 1", variant, got)
		}
	}
}

// What Bose's U-Boot must do to boot a slot: build that slot's kernel command line, attach
// the slot's rootfs partition, load the board's device tree to loadaddr, read the slot's
// kernel partition to kloadaddr, fix its header and boot it with the device tree. Running
// each recipe step by step, with variables expanded when the step runs as U-Boot does,
// must give exactly that, for both slots.
func TestStockRecipesBootTheSlotStockUBootExpects(t *testing.T) {
	t.Parallel()

	slots := map[string]struct{ part, kernel, mtd string }{
		"nand_boot":  {"Ping", "0x280000", "ubi.mtd=8,2048"},
		"nand_boot2": {"Pong", "0x780000", "ubi.mtd=9,2048"},
	}

	for _, entry := range stockRecipes() {
		key, _, _ := strings.Cut(entry, "=")
		slot := slots[key]
		env := factoryEnv(t)
		env.Set("variant", "binky")
		env.Set("module_type", "sm2")

		_, err := applyRecipes(env, stockRecipes())
		if err != nil {
			t.Fatal(err)
		}

		var steps []string

		bootargs := ""

		runStockEntry(t, env, key, func(cmd string) {
			if strings.HasPrefix(cmd, "bootm ") {
				bootargs, _ = env.Get("bootargs")
			}

			steps = append(steps, cmd)
		})

		want := []string{
			"echo Booting from nand " + strings.ToLower(slot.part) + "...",
			"mtdparts default",
			"ubi part NAND.File-System-" + slot.part + " 2048",
			"ubifsmount ubi0",
			"ubifsload 0x82000000 /boot/binky_sm2.dtb",
			"fdt addr 0x82000000",
			"nboot.e 0x80007fc0 0 " + slot.kernel,
			"fixsig",
			"bootm 0x80007fc0 - 0x82000000",
		}
		if strings.Join(steps, "; ") != strings.Join(want, "; ") {
			t.Errorf("%s runs\n  %q\nwant\n  %q", key, steps, want)
		}

		if !strings.Contains(bootargs, slot.mtd) || !strings.Contains(bootargs, "variant=binky module_type=sm2") {
			t.Errorf("%s boots with bootargs %q, want %s and the board's variant", key, bootargs, slot.mtd)
		}
	}
}

// runStockEntry runs one environment entry the way U-Boot's shell does for these recipes:
// steps split on ';', ${var} expanded as each step runs, run and setenv carried out, every
// other command handed to do.
func runStockEntry(t *testing.T, env *ubootenv.Env, key string, perform func(string)) {
	t.Helper()

	script, ok := env.Get(key)
	if !ok {
		t.Fatalf("no %s to run", key)
	}

	for step := range strings.SplitSeq(script, ";") {
		cmd := strings.Join(strings.Fields(os.Expand(step, func(v string) string {
			s, _ := env.Get(v)

			return s
		})), " ")

		name, rest, _ := strings.Cut(cmd, " ")
		switch name {
		case "":
		case "run":
			runStockEntry(t, env, rest, perform)
		case "setenv":
			k, v, _ := strings.Cut(rest, " ")
			env.Set(k, v)
		default:
			perform(cmd)
		}
	}
}

func mustRecipes(t *testing.T, variant string) []string {
	t.Helper()

	r, err := MainlineRecipes(variant)
	if err != nil {
		t.Fatal(err)
	}

	return r
}

// ADR 0010: on an sm2 board the selection also arms U-Boot's rollback to the other
// slot, a stock install takes it away again, and a hold never leaves the fallback
// pointing at the slot about to be erased.
func TestBootCountRollback(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(*ubootenv.Env) {})
	flasher := nand.installer(ping, pong)

	flasher.Target.BootCount = true

	err := flasher.SelectBootSlot(nand.read, pong, SoundTapMarkers(""))
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)
	if alt, _ := env.Get("altbootcmd"); alt != bootcmdPing {
		t.Errorf("altbootcmd = %q, want the running slot", alt)
	}

	if limit, _ := env.Get("bootlimit"); limit != "4" {
		t.Errorf("bootlimit = %q, want 4", limit)
	}

	// A second install from PING must not fall back into PONG while it rewrites it.
	err = flasher.HoldRunningSlot(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env = nand.env(t)
	if got, _ := env.Get("bootcmd"); got != bootcmdPing {
		t.Errorf("bootcmd after the hold = %q, want PING's", got)
	}

	if alt, _ := env.Get("altbootcmd"); alt != bootcmdPing {
		t.Errorf("altbootcmd after the hold = %q, want PING's", alt)
	}

	// PONG fails its boots and U-Boot falls back to PING: settling there keeps the
	// fallback on PING, so warm boots past bootlimit never lead back into PONG.
	err = flasher.SettleRunningSlot(nand.read, SoundTapMarkers(""))
	if err != nil {
		t.Fatal(err)
	}

	env = nand.env(t)
	if got, _ := env.Get("bootcmd"); got != bootcmdPing {
		t.Errorf("bootcmd after the fallback = %q, want PING's", got)
	}

	if alt, _ := env.Get("altbootcmd"); alt != bootcmdPing {
		t.Errorf("altbootcmd after the fallback = %q, want PING's, not the failed slot", alt)
	}

	err = flasher.SelectBootSlot(nand.read, pong, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"altbootcmd", "bootlimit"} {
		if v, ok := nand.env(t).Get(key); ok {
			t.Errorf("stock install left %s=%q", key, v)
		}
	}

	// The ST20 reads neither key, so it gets neither.
	st20 := newEnvNAND(t, func(*ubootenv.Env) {})

	err = st20.installer(ping, pong).SelectBootSlot(st20.read, pong, SoundTapMarkers(""))
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := st20.env(t).Get("altbootcmd"); ok {
		t.Error("altbootcmd written without BootCount")
	}
}

// A confirmed boot of PING whose fallback is PONG, the state after an install from
// PONG to PING: the selection already boots PING, but a hold before erasing PONG must
// still take the fallback off it.
func TestHoldMovesFallbackOffAlternate(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(env *ubootenv.Env) {
		env.Set("bootcmd", bootcmdPing)
		env.Set("altbootcmd", bootcmdPong)
		env.Set("bootlimit", "4")
	})
	in := nand.installer(ping, pong)

	in.Target.BootCount = true

	err := in.HoldRunningSlot(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)
	if got, _ := env.Get("bootcmd"); got != bootcmdPing {
		t.Errorf("bootcmd = %q, want PING's", got)
	}

	if alt, _ := env.Get("altbootcmd"); alt != bootcmdPing {
		t.Errorf("altbootcmd = %q, want PING's, not the slot about to be erased", alt)
	}
}

func TestBootCountDecode(t *testing.T) {
	t.Parallel()

	for value, want := range map[uint32]struct {
		count uint32
		ok    bool
	}{
		0x050001B0: {5, true}, // read off the WLA, 2026-10-08
		0x010001B0: {1, true}, // the ST10 after a power cycle
		0x00000000: {0, false},
	} {
		if count, ok := bootCount(value); count != want.count || ok != want.ok {
			t.Errorf("bootCount(%#x) = %d %v, want %d %v", value, count, ok, want.count, want.ok)
		}
	}
}

// The fallback is the only record that the selected slot failed; it is cleared only once
// the running slot is saved in its place.
func TestBootGuardClearsOnlyAfterTheSave(t *testing.T) {
	t.Parallel()

	saveErr := errEnvWriteFailed

	const fallback, plain = 0x050001B0, 0x010001B0 // counts 5 and 1 around BootLimit

	value := uint32(fallback)

	var seen uint32

	err := settleBootCount(&value, 0, func(fell bool) error {
		if !fell {
			t.Error("count 5 not taken for a fallback")
		}

		seen = value

		return saveErr
	})
	if !errors.Is(err, saveErr) || value != fallback {
		t.Errorf("failed save = %v, SCRATCH2 %#x, want the error and %#x kept", err, value, fallback)
	}

	if seen != fallback {
		t.Errorf("SCRATCH2 was %#x during the save, want %#x", seen, fallback)
	}

	err = settleBootCount(&value, 0, func(bool) error { return nil })
	if err != nil || value != 0 {
		t.Errorf("saved = %v, SCRATCH2 %#x, want cleared", err, value)
	}

	value = plain

	err = settleBootCount(&value, 0, func(fell bool) error {
		if fell {
			t.Error("a fallback on an ordinary boot")
		}

		return nil
	})
	if err != nil || value != 0 {
		t.Errorf("ordinary boot = %v, SCRATCH2 %#x, want cleared", err, value)
	}
}

// A cold reset clears SCRATCH2, so after power cuts the environment's count is the one
// that says U-Boot ran altbootcmd: the larger of the two decides.
func TestBootGuardTakesTheEnvironmentCount(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		scratch2, env uint32
		fallback      bool
	}{
		{0, 5, true},           // cold resets only: SCRATCH2 holds no count
		{0x010001B0, 5, true},  // a cold reset after the fallback, then count 1 in the RTC
		{0x050001B0, 0, true},  // warm resets of a confirmed slot
		{0x020001B0, 1, false}, // still trying the selection
		{0, 4, false},          // three power cuts before the confirm: the fourth boot is still the selection
		{0, 0, false},
	} {
		value := test.scratch2

		var fell bool

		err := settleBootCount(&value, test.env, func(f bool) error {
			fell = f

			return nil
		})
		if err != nil || value != 0 {
			t.Fatalf("%+v: err %v, SCRATCH2 %#x", test, err, value)
		}

		if fell != test.fallback {
			t.Errorf("%+v: fallback %v", test, fell)
		}
	}
}

// The selection an install makes is unconfirmed: upgrade_available and a count starting
// over go in with bootcmd, and the confirm, a settle after a fallback and a hold take
// them out again. Stock gets neither.
func TestUnconfirmedSelectionCountsInTheEnvironment(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(env *ubootenv.Env) { env.Set("bootcount", "6") })
	flasher := nand.installer(ping, pong)
	flasher.Target.BootCount = true

	writes := nand.writes

	err := flasher.SelectBootSlot(nand.read, pong, SoundTapMarkers(""))
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)
	if v, _ := env.Get("upgrade_available"); v != "1" || nand.writes != writes+1 {
		t.Fatalf("upgrade_available = %q in %d writes, want 1 in the selection's own", v, nand.writes-writes)
	}

	if v, ok := env.Get("bootcount"); ok {
		t.Errorf("an old count %q survived the selection", v)
	}

	count, err := flasher.PendingBootCount(nand.read)
	if err != nil || count != 0 {
		t.Errorf("pending count %d, %v", count, err)
	}
	// U-Boot counted two boots in the environment.
	err = flasher.rewriteEnv(nand.read, func(env *ubootenv.Env) (bool, error) {
		env.Set("bootcount", "2")

		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	count, err = flasher.PendingBootCount(nand.read)
	if err != nil || count != 2 {
		t.Errorf("pending count %d, %v, want 2", count, err)
	}
	// The selection has not booted: a confirm from the slot that made it (a reboot, a
	// restarted soundtapd) leaves its count alone.
	writes = nand.writes

	err = flasher.ConfirmPendingBoot(nand.read)
	if err != nil || nand.writes != writes {
		t.Fatalf("a confirm from the installing slot: %v, %d writes", err, nand.writes-writes)
	}

	count, err = flasher.PendingBootCount(nand.read)
	if err != nil || count != 2 {
		t.Errorf("pending count %d, %v after a confirm from the installing slot, want 2", count, err)
	}

	booted := nand.installer(pong, ping) // the new slot, booted
	booted.Target.BootCount = true

	for name, clearPending := range map[string]func() error{
		"confirm": func() error { return booted.ConfirmPendingBoot(nand.read) },
		"settle":  func() error { return flasher.SettleRunningSlot(nand.read, SoundTapMarkers("")) },
		"hold":    func() error { return flasher.HoldRunningSlot(nand.read) },
	} {
		err = flasher.SelectBootSlot(nand.read, pong, SoundTapMarkers(""))
		if err != nil {
			t.Fatal(err)
		}

		err = clearPending()
		if err != nil {
			t.Fatal(err)
		}

		env := nand.env(t)
		for _, key := range []string{"upgrade_available", "bootcount"} {
			if v, ok := env.Get(key); ok {
				t.Errorf("%s left %s=%q", name, key, v)
			}
		}
	}

	writes = nand.writes

	err = flasher.ConfirmPendingBoot(nand.read)
	if err != nil || nand.writes != writes {
		t.Errorf("a confirm with nothing pending: %v, %d writes", err, nand.writes-writes)
	}

	err = flasher.SelectBootSlot(nand.read, pong, nil)
	if err != nil {
		t.Fatal(err)
	}

	if v, ok := nand.env(t).Get("upgrade_available"); ok {
		t.Errorf("a stock selection set upgrade_available=%q", v)
	}
}

func TestPlanBootCountOnEveryModel(t *testing.T) {
	t.Parallel()

	mtd := map[string]Partition{}
	for name, idx := range map[string]int{kernelPing: 6, kernelPong: 7, rootfsPing: 8, rootfsPong: 9} {
		mtd[name] = Partition{Index: idx, Size: 0x500000, EraseSize: 0x20000}
	}

	for cmdline, want := range map[string]bool{
		"ubi.mtd=9,2048 variant=rhino module_type=sm2":  true,
		"ubi.mtd=9,2048 variant=spotty module_type=scm": true,
	} {
		target, err := Plan(cmdline, mtd)
		if err != nil {
			t.Fatal(err)
		}

		if target.BootCount != want {
			t.Errorf("%q: BootCount = %v", cmdline, target.BootCount)
		}
	}
}

// A RAM recovery install writes the slot the environment is not booting and selects it.
// The fallback must then name the slot it replaced, or the next boot that fails U-Boot's
// bootlimit "falls back" into the slot that is failing.
func TestRecoveryInstallArmsRollbackToThePreviousSlot(t *testing.T) {
	t.Parallel()

	table := map[string]Partition{}
	for name, idx := range map[string]int{kernelPing: 6, kernelPong: 7, rootfsPing: 8, rootfsPong: 9} {
		table[name] = Partition{Index: idx, Size: 0x500000, EraseSize: 0x20000}
	}
	// After an ordinary install from PING: PONG is selected, PING is the fallback.
	nand := newEnvNAND(t, func(env *ubootenv.Env) {
		env.Set("bootcmd", bootcmdPong)
		env.Set("altbootcmd", bootcmdPing)
		env.Set("bootlimit", "4")
	})

	target, err := RecoveryPlan(table, SelectedSlot(nand.env(t)))
	if err != nil {
		t.Fatal(err)
	}

	in := nand.installer(target.Running, target.Alternate)

	in.Target.BootCount = target.BootCount

	err = in.SelectBootSlot(nand.read, target.Alternate, SoundTapMarkers(""))
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)
	if got, _ := env.Get("bootcmd"); got != bootcmdPing {
		t.Fatalf("bootcmd = %q, want PING's", got)
	}

	if alt, _ := env.Get("altbootcmd"); alt != bootcmdPong {
		t.Errorf("altbootcmd = %q, want PONG's: the fallback is the slot that is selected", alt)
	}
}

// A speaker that is not reinstalled keeps the bootlimit the soundtapd that installed it
// wrote. The confirm brings an armed one to BootLimit in its own write, once; an
// environment without one (no rollback armed, stock) is left alone.
func TestConfirmBringsBootLimitUpToDate(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(env *ubootenv.Env) {
		env.Set("bootcmd", bootcmdPong)
		env.Set("altbootcmd", bootcmdPing)
		env.Set("bootlimit", "3")
		env.Set("upgrade_available", "1")
		env.Set("bootcount", "2")
	})
	flasher := nand.installer(pong, ping)
	flasher.Target.BootCount = true

	writes := nand.writes

	err := flasher.ConfirmPendingBoot(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)
	if v, _ := env.Get("bootlimit"); v != strconv.Itoa(BootLimit) || nand.writes != writes+1 {
		t.Errorf("bootlimit = %q in %d writes, want %d in the confirm's one", v, nand.writes-writes, BootLimit)
	}

	for _, key := range []string{"upgrade_available", "bootcount"} {
		if v, ok := env.Get(key); ok {
			t.Errorf("the confirm left %s=%q", key, v)
		}
	}
	// Confirmed already, with the old limit: one write for the limit alone.
	err = flasher.rewriteEnv(nand.read, func(env *ubootenv.Env) (bool, error) {
		env.Set("bootlimit", "3")

		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	writes = nand.writes

	err = flasher.ConfirmPendingBoot(nand.read)
	if err != nil || nand.writes != writes+1 {
		t.Fatalf("confirm of an old limit: %v, %d writes", err, nand.writes-writes)
	}

	if v, _ := nand.env(t).Get("bootlimit"); v != strconv.Itoa(BootLimit) {
		t.Errorf("bootlimit = %q, want %d", v, BootLimit)
	}
	// Then never again, and never one that was not there.
	writes = nand.writes

	err = flasher.ConfirmPendingBoot(nand.read)
	if err != nil || nand.writes != writes {
		t.Errorf("a second confirm: %v, %d writes", err, nand.writes-writes)
	}

	err = flasher.rewriteEnv(nand.read, func(env *ubootenv.Env) (bool, error) {
		env.Delete("bootlimit")

		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	writes = nand.writes

	err = flasher.ConfirmPendingBoot(nand.read)
	if err != nil || nand.writes != writes {
		t.Errorf("a confirm without bootlimit: %v, %d writes", err, nand.writes-writes)
	}

	if v, ok := nand.env(t).Get("bootlimit"); ok {
		t.Errorf("the confirm added bootlimit=%q", v)
	}
}

// Our U-Boot before 0.1.0-alpha.10 saved board_serial out of uninitialised SRAM with the
// boot count, newlines and all, as it did on an ST10 (2026-11-23). fw_printenv prints such a
// value over several lines; the boot count still reads, and the confirm clears it and, as
// board_serial is retired, removes the value with it.
func TestConfirmReadsAnEnvironmentWithAMultiLineValue(t *testing.T) {
	t.Parallel()

	garbage := "\x01\xb8(b\f\xab\xf1\n\xb2%\xc1\n:\xd4=\xf1[\x8b}oO\n\x80\xa7"
	nand := newEnvNAND(t, func(env *ubootenv.Env) {
		err := SelectSlot(env, pong, SoundTapMarkers(""))
		if err != nil {
			t.Fatal(err)
		}

		env.Set("board_serial", garbage)
		env.Set("upgrade_available", "1")
		env.Set("bootcount", "1")
	})
	flasher := nand.installer(pong, ping)

	flasher.Target.BootCount = true

	n, err := flasher.PendingBootCount(nand.read)
	if err != nil || n != 1 {
		t.Fatalf("pending count %d, err %v", n, err)
	}

	err = flasher.ConfirmPendingBoot(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)
	if v, ok := env.Get("upgrade_available"); ok {
		t.Errorf("the confirm left upgrade_available=%q", v)
	}

	if v, ok := env.Get("board_serial"); ok {
		t.Errorf("board_serial = %q, want it removed with the confirm", v)
	}
}

// The way back of alpha.16 left a 14-entry environment: Bose's recipes and the entries they
// read, but none of the NAND places Bose's U-Boot reads itself. Without
// fs_manufacturing_address it never reads the manufacturing data and forces variant=mfg on a
// board whose environment names no variant (the WLA, 2026-12-05). Such an environment gets
// them on the next way back, with the values of every stock environment we hold.
func TestInstallStockRecipesPutsBoseLayout(t *testing.T) {
	t.Parallel()

	stock := map[string]map[string]string{}

	for _, model := range []string{"wla", "st10", "st20", "st300"} {
		raw, err := os.ReadFile("../../../os/tests/boot/testdata/stock-env/" + model + ".env")
		if err != nil {
			t.Fatal(err)
		}

		stock[model] = map[string]string{}

		for line := range strings.Lines(string(raw)) {
			key, value, _ := strings.Cut(strings.TrimRight(line, "\n"), "=")
			stock[model][key] = value
		}
	}

	nand := newEnvNAND(t, func(*ubootenv.Env) {})
	inst := nand.installer(ping, pong)

	rebuilt, err := inst.rebuiltEnv("binky")
	if err != nil {
		t.Fatal(err)
	}

	putStockDefaults(rebuilt)

	for _, entry := range stockLayout() {
		key, _, _ := strings.Cut(entry, "=")
		rebuilt.Delete(key)
	}

	err = ubootenvtest.Image(nand.nand, "/dev/mtd5", "/dev/mtd4", rebuilt)
	if err != nil {
		t.Fatal(err)
	}

	err = inst.InstallStockRecipes(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)

	for _, entry := range stockLayout() {
		key, value, _ := strings.Cut(entry, "=")

		got, ok := env.Get(key)
		if got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}

		if !ok {
			t.Errorf("%s missing after the way back", key)
		}

		for model, entries := range stock {
			if entries[key] != got {
				t.Errorf("%s = %q, stock %s has %q", key, got, model, entries[key])
			}
		}
	}
}

// The way back fills in only the NAND places an environment lacks: a speaker whose
// environment already names one keeps its own value, even when it differs from the value
// every stock environment we hold shares.
func TestInstallStockRecipesKeepsASpeakersOwnLayout(t *testing.T) {
	t.Parallel()

	nand := newEnvNAND(t, func(*ubootenv.Env) {})
	inst := nand.installer(ping, pong)

	rebuilt, err := inst.rebuiltEnv("binky")
	if err != nil {
		t.Fatal(err)
	}

	putStockDefaults(rebuilt)
	rebuilt.Delete("fs_manufacturing_address")
	rebuilt.Set("fs_persistent_size", "0x1a00000")

	err = ubootenvtest.Image(nand.nand, "/dev/mtd5", "/dev/mtd4", rebuilt)
	if err != nil {
		t.Fatal(err)
	}

	err = inst.InstallStockRecipes(nand.read)
	if err != nil {
		t.Fatal(err)
	}

	env := nand.env(t)

	if got, _ := env.Get("fs_persistent_size"); got != "0x1a00000" {
		t.Errorf("fs_persistent_size = %q, want the speaker's own 0x1a00000", got)
	}

	if got, _ := env.Get("fs_manufacturing_address"); got != "0xfe00000" {
		t.Errorf("fs_manufacturing_address = %q, want it filled in as 0xfe00000", got)
	}
}
