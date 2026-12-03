// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/ubootenv"
	"github.com/stein155/soundtap/app/internal/ubootenv/ubootenvtest"
)

// st10StockEnv is a stock SoundTouch 10's environment as Bose's U-Boot left it (NAND backup of
// 2026-09-19): each entry's name and the length of its value, 6486 bytes in all
// (ST10_STOCK_ENV in os/tests/boot/test_uboot_usb_recovery.py).
func st10StockEnv() map[string]int {
	return map[string]int{
		"autoload": 3, "baudrate": 6, "bootargs": 96, "bootargs_defaults": 51, "bootcmd": 13, "bootdelay": 1,
		"bootfile": 6, "console": 14, "country_code": 2, "env_nand_address": 8, "env_nand_size": 7, "ethaddr": 17,
		"fs_manufacturing_address": 9, "fs_manufacturing_size": 7, "fs_persistent_address": 9,
		"fs_persistent_size": 9, "fs_swupdate_address": 9, "fs_swupdate_size": 8, "fsfile": 7,
		"kernel0_nand_address": 8, "kernel0_nand_size": 8, "kernel1_nand_address": 8, "kernel1_nand_size": 8,
		"kloadaddr": 10, "load_MLO_from_usb": 51, "load_fs_from_usb": 74, "load_kernel_from_usb": 71,
		"load_uboot_from_usb": 70, "loadaddr": 10, "memtest": 101, "memtest_img_siz": 6, "memtest_load": 148,
		"memtest_nand_addr": 7, "mlo_nand_address": 1, "mlo_nand_size": 7, "module_type": 3, "nand_args": 298,
		"nand_args2": 298, "nand_boot": 288, "nand_boot2": 289, "nand_boot_partition": 23,
		"nand_boot_partition0": 1, "nand_boot_partition1": 1, "nand_img_siz": 20, "nand_root": 42,
		"nand_root_fs_type": 16, "nand_root_write": 1, "nand_src_addr": 23, "perform_uboot_update": 150,
		"region_code": 2, "rootfs_perms": 2, "rootpath": 14, "script_addr": 10, "spi_bus_no": 1,
		"standalone_loadaddr": 10, "stderr": 6, "stdin": 6, "stdout": 6, "ubi_fs0_nand_address": 8,
		"ubi_fs0_nand_size": 9, "ubi_fs1_nand_address": 9, "ubi_fs1_nand_size": 9, "uboot_nand_address": 7,
		"uboot_nand_size": 8, "uboot_version": 50, "ubootfile": 10, "update_all": 270, "update_fs": 111,
		"update_fs0": 89, "update_fs1": 89, "update_kernel": 118, "update_kernel0": 92, "update_kernel1": 91,
		"update_kfs": 226, "update_uboot": 61, "usb": 136, "usb_args": 230, "usb_dtb_boot": 197, "usb_uboot": 67,
		"variant": 5, "variant_mode": 6, "variant_raw": 4, "write_MLO_to_nand": 127, "write_fs0_to_nand": 155,
		"write_fs1_to_nand": 155, "write_kernel0_to_nand": 141, "write_kernel1_to_nand": 141,
		"write_uboot_to_nand": 133,
	}
}

// st20Extra is what a SoundTouch 20's stock environment holds besides: an oled_type, a
// six-letter variant and ReTouch's leftovers, 7662 bytes in all with no region_code (NAND
// backup of 2026-09-23).
func st20Extra() map[string]int {
	return map[string]int{
		"oled_type": 1, "variant": 6, "retouch_diag1": 237, "retouch_diag2": 180, "retouch_diag3": 314,
		"retouch_diag4": 88, "retouch_fallback": 137, "r_bus": 1, "r_drv": 1, "r_glow": 1, "r_gout": 1,
		"r_hcd": 1, "r_hm": 1, "r_idmux": 1, "r_magic": 1, "r_newdev": 1, "r_sda": 1, "r_sda1": 1,
		"r_session": 1, "r_storage": 1, "r_timeout": 1, "r_vvalid": 1,
	}
}

// st10Leftovers stand for what an earlier firmware left in the ST10 that refused Bose's file
// on alpha.13 with soundtap.recovery=-27: at least 400 bytes past what an installed stock
// environment leaves free. The names are invented.
func st10Leftovers() map[string]int {
	return map[string]int{
		"retouch_diag1": 237, "retouch_diag3": 314, "rootfstype": 6, "optargs_old": 40,
		// What a pre-alpha.10 U-Boot saved from the blank board EEPROM, and a development slot.
		"board_name": 80, "board_rev": 71, "board_serial": 66, "rt_slot": 4,
	}
}

// lengths is how many bytes entries of these value lengths take: key=value and its NUL each.
func lengths(entries map[string]int) int {
	n := 0
	for k, v := range entries {
		n += len(k) + 1 + v + 1
	}

	return n
}

// installedEnv is a speaker as SoundTap leaves it: Bose's entries at their lengths, our
// recipes, a selection with its rollback, the markers, the entries our U-Boot sets at every
// boot, and extra.
func installedEnv(t *testing.T, stock map[string]int, variant string, extra map[string]int) *ubootenv.Env {
	t.Helper()

	env := ubootenv.NewEnv()
	for k, n := range stock {
		env.Set(k, strings.Repeat("x", n))
	}

	for k, n := range extra {
		env.Set(k, strings.Repeat("x", n))
	}

	env.Set("variant", variant)

	recipes, err := MainlineRecipes(variant)
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range append(recipes, noConsoleWait) {
		k, v, _ := strings.Cut(r, "=")
		env.Set(k, v)
	}

	err = SelectSlot(env, ping, SoundTapMarkers("NAND.Persistent-Storage"))
	if err != nil {
		t.Fatal(err)
	}

	env.Set(altKey, "run nand_boot2;")
	env.Set(limitKey, "4")
	env.Set(pendingKey, "1")
	env.Set(countKey, "1")

	for _, key := range ubootRuntimeKeys() {
		env.Set(key, "00:00:00:00:00:00") // as long as a MAC address
	}

	return env
}

func TestLegacyFitStockST10(t *testing.T) {
	t.Parallel()

	if got := lengths(st10StockEnv()) + 1; got != 6486 {
		t.Fatalf("the ST10 table takes %d bytes, the backup 6486", got)
	}

	fit := LegacyFitOf(installedEnv(t, st10StockEnv(), "rhino", nil))
	if !fit.Fits(LegacyEnvMargin + 256) {
		t.Errorf("an installed stock ST10 takes %d bytes", fit.Used)
	}
}

// The ST10 that refused Bose's file on alpha.13: with every entry but the derived ones in the
// copy it did not fit; with only the ones Bose's U-Boot and the way back need, it does.
func TestLegacyFitST10WithItsHistory(t *testing.T) {
	t.Parallel()

	if lengths(st10Leftovers()) < 400 {
		t.Fatal("the leftovers are smaller than what refused the stick")
	}

	fit := LegacyFitOf(installedEnv(t, st10StockEnv(), "rhino", st10Leftovers()))
	if !fit.Fits(LegacyEnvMargin) {
		t.Fatalf("takes %d bytes", fit.Used)
	}

	if fit.Used+lengths(st10Leftovers())+LegacyEnvMargin <= ubootenv.LegacySize {
		t.Error("the leftovers would have fit without the allow-list: no refusal to replace")
	}

	if fit.LeftOut[0] != "retouch_diag3" {
		t.Errorf("left out, largest first: %q", fit.LeftOut)
	}

	if !slices.Equal(fit.Retired, []string{
		"retouch_diag3", "retouch_diag1", "board_name", "board_rev", "board_serial", "rt_slot",
	}) ||
		!slices.Equal(fit.Unknown, []string{"optargs_old", "rootfstype"}) {
		t.Errorf("retired %q, unknown %q", fit.Retired, fit.Unknown)
	}
}

// A SoundTouch 20's 7662-byte stock environment, ReTouch's leftovers included, fits.
func TestLegacyFitStockST20(t *testing.T) {
	t.Parallel()

	stock := map[string]int{}
	extra := map[string]int{}

	for k, n := range st10StockEnv() {
		if k != "region_code" {
			stock[k] = n
		}
	}

	for k, n := range st20Extra() {
		if strings.HasPrefix(k, "r_") || strings.HasPrefix(k, "retouch") {
			extra[k] = n
		} else {
			stock[k] = n
		}
	}

	if got := lengths(stock) + lengths(extra) + 1; got != 7662 {
		t.Fatalf("the ST20 table takes %d bytes, the backup 7662", got)
	}

	fit := LegacyFitOf(installedEnv(t, stock, "spotty", extra))
	if !fit.Fits(LegacyEnvMargin) {
		t.Errorf("an installed stock ST20 takes %d bytes", fit.Used)
	}

	if len(fit.LeftOut) != len(extra)+len(ubootRuntimeKeys()) || len(fit.Retired) != len(extra) ||
		len(fit.Unknown) != 0 {
		t.Errorf("left out %q, retired %q, unknown %q", fit.LeftOut, fit.Retired, fit.Unknown)
	}
}

// The way back refuses before it writes anything when Bose's own entries leave no room.
func TestCheckLegacyEnvFitsRefuses(t *testing.T) {
	t.Parallel()

	fake := newRawNAND()
	env := installedEnv(t, st10StockEnv(), "rhino", st10Leftovers())

	err := ubootenvtest.Image(fake.nand, "/dev/mtd5", "/dev/mtd4", env)
	if err != nil {
		t.Fatal(err)
	}

	inst := fake.installer(true)

	err = inst.CheckLegacyEnvFits(fake.read)
	if err != nil {
		t.Fatalf("the ST10 with its leftovers is refused: %v", err)
	}

	env.Set("bootargs", strings.Repeat("x", 600))

	fake = newRawNAND()

	err = ubootenvtest.Image(fake.nand, "/dev/mtd5", "/dev/mtd4", env)
	if err != nil {
		t.Fatal(err)
	}

	inst = fake.installer(true)

	err = inst.CheckLegacyEnvFits(fake.read)
	if !errors.Is(err, ErrLegacyEnvTooBig) {
		t.Fatalf("got %v, want ErrLegacyEnvTooBig", err)
	}

	for _, c := range fake.cmds {
		if !strings.HasPrefix(c, "fw_printenv") {
			t.Errorf("ran %q", c)
		}
	}
}
